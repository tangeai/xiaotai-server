package handler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/model"
	"thing-connect/internal/physid"
	"thing-connect/internal/service"
	"thing-connect/internal/store"
	mysqlstore "thing-connect/internal/store/mysql"
	"thing-connect/internal/testenv"
)

type reportDeviceStore struct {
	store.DeviceStore
}

const reportFixtureKey = "report-upgrade-fixture-key"

func (reportDeviceStore) GetDeviceKey(_ context.Context, id string) (*model.DevicePool, error) {
	return &model.DevicePool{DeviceID: id, DeviceKey: reportFixtureKey}, nil
}

func (reportDeviceStore) GetBindByDeviceID(context.Context, string) (*model.DeviceBind, error) {
	return nil, nil //nolint:nilnil // absence is the DeviceStore lookup contract
}

const reportVerificationIndex = "device:verification:expiry"

// Give the verification quota its own keys so existing reports in the same
// Redis database cannot affect admission or be removed by test cleanup.
type reportQuotaKeys string

func (reportQuotaKeys) DialHook(next redis.DialHook) redis.DialHook { return next }

func (keys reportQuotaKeys) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		keys.isolate(cmd)
		return next(ctx, cmd)
	}
}

func (keys reportQuotaKeys) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		for _, cmd := range cmds {
			keys.isolate(cmd)
		}
		return next(ctx, cmds)
	}
}

func (keys reportQuotaKeys) isolate(cmd redis.Cmder) {
	args := cmd.Args()
	for i, value := range args[1:] {
		arg, _ := value.(string)
		switch arg {
		case reportVerificationIndex, "global:pending_codes", "device:verification:review_gate":
			args[i+1] = string(keys) + arg
		}
	}
}

func TestDeviceReportSignedUpgradeRetry(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = rdb.Close() })
	ctx := context.Background()
	rdb.AddHook(reportQuotaKeys(fmt.Sprintf("test:report-upgrade:%d:", time.Now().UnixNano())))
	t.Cleanup(func() {
		if err := rdb.Del(ctx, reportVerificationIndex, "global:pending_codes", "device:verification:review_gate").Err(); err != nil {
			t.Error(err)
		}
	})
	cache := mysqlstore.NewCacheStore(rdb)
	service.RegisterErrors()
	gin.SetMode(gin.TestMode)

	for _, tc := range []struct {
		name     string
		occupied int
		stale    bool
	}{
		{name: "below quota", occupied: 1},
		{name: "at quota", occupied: 2},
		{name: "mismatched anonymous replay", occupied: 1, stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limits := service.DefaultServiceConfig()
			limits.GlobalMaxPendingCodes = 2
			limits.IPRateLimitMaxFingerprints = 2
			router := gin.New()
			NewServer(service.NewDeviceService(reportDeviceStore{}, cache, cfg.JWTSecret, limits)).Register(router)

			fixtureID := strconv.FormatInt(time.Now().UnixNano(), 16)
			deviceID := "report-upgrade-" + fixtureID
			mac := "upgrade-" + fixtureID
			hash := physid.Hash(mac)
			rateKey := "rate:" + hash
			replayKey := "rate_reply:" + hash
			ip := netip.MustParseAddr(fmt.Sprintf("2001:db8::%s:%s", fixtureID[8:12], fixtureID[12:16])).String()
			remote := "[" + ip + "]:12345"
			t.Cleanup(func() {
				if err := rdb.Del(ctx, "rate_ip_fps:"+ip, "nonce:"+fixtureID+"-upgrade", "nonce:"+fixtureID+"-retry").Err(); err != nil {
					t.Error(err)
				}
			})

			report := func(mac, nonce string, wantStatus, wantCode int) (store.DeviceCodeGeneration, string) {
				t.Helper()
				req := httptest.NewRequest(http.MethodPost, "/v1/device/report", strings.NewReader(fmt.Sprintf(`{"mac":%q,"chip_uid":"legacy","device_rand":"legacy"}`, mac)))
				req.RemoteAddr = remote
				req.Header.Set("Content-Type", "application/json")
				if nonce != "" {
					ts := strconv.FormatInt(time.Now().Unix(), 10)
					signature := hmac.New(sha256.New, []byte(reportFixtureKey))
					_, _ = signature.Write([]byte(deviceID + ts + nonce))
					req.Header.Set("X-Device-Id", deviceID)
					req.Header.Set("X-Timestamp", ts)
					req.Header.Set("X-Nonce", nonce)
					req.Header.Set("X-Signature", base64.StdEncoding.EncodeToString(signature.Sum(nil)))
				}
				res := httptest.NewRecorder()
				router.ServeHTTP(res, req)
				var body struct {
					Code int
					Data struct {
						Code         string `json:"code"`
						TempToken    string `json:"temp_token"`
						TempClientID string `json:"temp_client_id"`
					}
				}
				if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if res.Code != wantStatus || body.Code != wantCode {
					t.Fatalf("report signed=%t: HTTP/code = %d/%d, want %d/%d", nonce != "", res.Code, body.Code, wantStatus, wantCode)
				}
				return store.DeviceCodeGeneration{Code: body.Data.Code, TempToken: body.Data.TempToken, TempClientID: body.Data.TempClientID}, res.Header().Get("Retry-After")
			}
			cleanVerification := func(mac string, generation store.DeviceCodeGeneration) {
				t.Helper()
				t.Cleanup(func() {
					if err := cache.DelVerifyAndCode(ctx, physid.Hash(mac), generation); err != nil {
						t.Error(err)
					}
				})
			}
			assertQuota := func() {
				t.Helper()
				now, err := rdb.Time(ctx).Result()
				if err != nil {
					t.Fatal(err)
				}
				n, err := rdb.ZCount(ctx, reportVerificationIndex, "("+strconv.FormatInt(now.UnixMilli(), 10), "+inf").Result()
				if err != nil || n != int64(tc.occupied) {
					t.Fatalf("live verification count = %d, err = %v, want %d", n, err, tc.occupied)
				}
			}

			if tc.occupied == 2 {
				other := mac + "-other"
				generation, _ := report(other, "", http.StatusOK, 200)
				cleanVerification(other, generation)
			}
			anonymous, _ := report(mac, "", http.StatusOK, 200)
			cleanVerification(mac, anonymous)
			if tc.occupied == 2 {
				// L2 precedes both replay and the global quota. Its retry
				// interval must remain distinct from the code TTL.
				_, retryAfter := report(mac+"-third", "", http.StatusTooManyRequests, apiresp.CodeRateLimit)
				if retryAfter != strconv.Itoa(int(limits.IPRateLimitWindow.Seconds())) {
					t.Fatalf("IP limit Retry-After = %q", retryAfter)
				}
			}
			if replay, _ := report(mac, "", http.StatusOK, 200); replay != anonymous {
				t.Fatal("anonymous replay returned different credentials")
			}
			assertQuota()

			if tc.stale {
				replay, err := json.Marshal(service.ReportResult{Code: anonymous.Code, TempToken: "stale-token", TempClientID: anonymous.TempClientID})
				if err != nil {
					t.Fatal(err)
				}
				if err := rdb.Set(ctx, replayKey, replay, limits.CodeTTL).Err(); err != nil {
					t.Fatal(err)
				}
				_, retryAfter := report(mac, fixtureID+"-upgrade", http.StatusConflict, apiresp.CodeVerifyPending)
				if retryAfter != strconv.Itoa(int(limits.CodeTTL.Seconds())) {
					t.Fatalf("upgrade conflict Retry-After = %q", retryAfter)
				}
				if got, err := cache.GetDeviceCodeLookup(ctx, anonymous.Code); err != nil || got != hash {
					t.Fatalf("active anonymous code lookup = %q, err = %v", got, err)
				}
				assertQuota()
				return
			}

			// Keep the lost response only as the expected credential snapshot.
			signed, _ := report(mac, fixtureID+"-upgrade", http.StatusOK, 200)
			generation := signed
			generation.DeviceID = deviceID
			cleanVerification(mac, generation)
			if signed.TempClientID == anonymous.TempClientID || signed.TempToken == anonymous.TempToken {
				t.Fatal("upgrade reused anonymous credentials")
			}
			if n, err := rdb.Exists(ctx, rateKey).Result(); err != nil || n != 0 {
				t.Fatalf("upgrade should clear L3 counter: exists = %d, err = %v", n, err)
			}
			assertQuota()

			expiry := func(key string) time.Duration {
				t.Helper()
				value, err := rdb.PExpireTime(ctx, key).Result()
				if err != nil || value <= 0 {
					t.Fatalf("expiry of %q = %v, err = %v", key, value, err)
				}
				return value
			}
			keys := []string{"verify:" + hash, "device_code_lookup:" + signed.Code, replayKey, "pending_bind:" + deviceID, "report_fp:" + deviceID}
			deadlines := make([]time.Duration, len(keys))
			for i, key := range keys {
				deadlines[i] = expiry(key)
			}
			// Cross Redis' millisecond clock boundary before checking deadlines.
			time.Sleep(2 * time.Millisecond)

			nonce := fixtureID + "-retry"
			if replay, _ := report(mac, nonce, http.StatusOK, 200); replay != signed {
				t.Fatal("first retry returned different signed credentials")
			}
			report(mac, nonce, http.StatusUnauthorized, apiresp.CodeSigFail)
			if n, err := rdb.Get(ctx, rateKey).Int(); err != nil || n != 1 {
				t.Fatalf("L3 counter after a fresh and duplicate nonce = %d, err = %v, want 1", n, err)
			}
			assertQuota()
			for i, key := range keys {
				if got := expiry(key); got != deadlines[i] {
					t.Errorf("expiry of %q changed from %v to %v", key, deadlines[i], got)
				}
			}
		})
	}
}
