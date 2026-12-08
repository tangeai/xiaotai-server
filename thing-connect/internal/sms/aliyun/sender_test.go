package aliyun

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"

	"thing-connect/internal/cache"
	"thing-connect/internal/service"
	"thing-connect/internal/smslog"
	"thing-connect/internal/testenv"
)

type fakeSMSClient func(context.Context, *openapi.Params, *openapi.OpenApiRequest, *dara.RuntimeOptions) (map[string]any, error)

//nolint:staticcheck // The Alibaba Cloud SDK defines this method name.
func (f fakeSMSClient) CallApiWithCtx(ctx context.Context, params *openapi.Params, request *openapi.OpenApiRequest, opts *dara.RuntimeOptions) (map[string]any, error) {
	return f(ctx, params, request, opts)
}

func TestSenderSelectsTemplateAndSanitizesProviderErrors(t *testing.T) {
	for _, tc := range []struct {
		purpose  service.PhoneCodePurpose
		template string
		accepted bool
	}{
		{service.PhoneRegistration, "SMS_1000", true},
		{service.PhonePasswordReset, "SMS_2000", false},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		s := &sender{config: Config{SignName: "测试签名", RegistrationTemplate: "SMS_1000", ResetTemplate: "SMS_2000", CodeParameter: "number"}}
		s.client = fakeSMSClient(func(actual context.Context, params *openapi.Params, request *openapi.OpenApiRequest, _ *dara.RuntimeOptions) (map[string]any, error) {
			if actual.Done() != ctx.Done() || *params.Action != "SendSms" || *params.Protocol != "HTTPS" || *params.Method != "POST" {
				t.Fatal("invalid Aliyun operation")
			}
			if *request.Query["TemplateCode"] != tc.template || *request.Query["TemplateParam"] != `{"number":"012345"}` {
				t.Fatal("wrong purpose template or verification parameter")
			}
			if tc.accepted {
				return map[string]any{"body": map[string]any{"Code": "OK"}}, nil
			}
			return nil, errors.New("provider error with request details")
		})
		_, err := s.SendPhoneCode(ctx, tc.purpose, "+8619900000123", "012345")
		cancel()
		if tc.accepted && err != nil || !tc.accepted && !errors.Is(err, service.ErrPhoneCodeDelivery) {
			t.Fatal("unexpected sanitized result", err)
		}
	}
}

func TestSendSMSWithSDK(t *testing.T) {
	const requestID = "F655A8D5-B967-440B-8683-DAD6FF8DE990"
	const bizID = "90061974693649840000"
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		untrusted  bool
		timeout    bool
		refused    bool
		wantErr    error
		wantReason string
		want       smslog.ProviderResult
	}{
		{name: "accepted", status: 200, body: `{"Code":"OK","RequestId":"` + requestID + `","BizId":"` + bizID + `"}`,
			want: smslog.ProviderResult{Category: "accepted", Code: "OK", HTTPStatus: 200,
				RequestIDFingerprint: fingerprint(requestIDPattern, requestID), BizIDFingerprint: fingerprint(bizIDPattern, bizID)}},
		{name: "business reject", status: 200, body: `{"Code":"isv.SMS_TEMPLATE_ILLEGAL","Message":"sensitive data"}`,
			wantErr: service.ErrPhoneCodeRejected, wantReason: "provider_template_invalid",
			want: smslog.ProviderResult{Category: "rejected", Code: "isv.SMS_TEMPLATE_ILLEGAL", HTTPStatus: 200}},
		{name: "HTTP no permission", status: 403, body: `{"Code":"NoPermission","RequestId":"` + requestID + `","Message":"sensitive data"}`,
			wantErr: service.ErrPhoneCodeRejected, wantReason: "provider_permission_denied",
			want: smslog.ProviderResult{Category: "http", Code: "NoPermission", HTTPStatus: 403,
				RequestIDFingerprint: fingerprint(requestIDPattern, requestID)}},
		{name: "HTTP RAM denied", status: 403, body: `{"Code":"Forbidden.RAM"}`,
			wantErr: service.ErrPhoneCodeRejected, wantReason: "provider_permission_denied",
			want: smslog.ProviderResult{Category: "http", Code: "Forbidden.RAM", HTTPStatus: 403}},
		{name: "HTTP invalid access key", status: 403, body: `{"Code":"InvalidAccessKeyId.NotFound"}`,
			wantErr: service.ErrPhoneCodeRejected, wantReason: "provider_auth_invalid",
			want: smslog.ProviderResult{Category: "http", Code: "InvalidAccessKeyId.NotFound", HTTPStatus: 403}},
		{name: "HTTP invalid request signature", status: 400, body: `{"Code":"SignatureDoesNotMatch"}`,
			wantErr: service.ErrPhoneCodeRejected, wantReason: "provider_auth_invalid",
			want: smslog.ProviderResult{Category: "http", Code: "SignatureDoesNotMatch", HTTPStatus: 400}},
		{name: "RAM business reject", status: 200, body: `{"Code":"isv.RAM_PERMISSION_DENY"}`,
			wantErr: service.ErrPhoneCodeRejected, wantReason: "provider_permission_denied",
			want: smslog.ProviderResult{Category: "rejected", Code: "isv.RAM_PERMISSION_DENY", HTTPStatus: 200}},
		{name: "non-JSON HTTP forbidden", status: 403, body: `<html>sensitive data</html>`,
			wantErr: service.ErrPhoneCodeDelivery, want: smslog.ProviderResult{Category: "http", HTTPStatus: 403}},
		{name: "HTTP upstream failure", status: 503, body: `{"Code":"ServiceUnavailable"}`,
			wantErr: service.ErrPhoneCodeDelivery, want: smslog.ProviderResult{Category: "http", Code: "ServiceUnavailable", HTTPStatus: 503}},
		{name: "non-JSON HTTP error", status: 502, body: `<html>sensitive data</html>`,
			wantErr: service.ErrPhoneCodeDelivery, want: smslog.ProviderResult{Category: "http", HTTPStatus: 502}},
		{name: "unsafe fields", status: 400, body: `{"Code":"testAccessKey123","RequestId":"012345","BizId":"19900000123","Message":"sensitive data"}`,
			wantErr: service.ErrPhoneCodeDelivery, want: smslog.ProviderResult{Category: "http", Code: "unrecognized", HTTPStatus: 400}},
		{name: "missing business code", status: 200, body: `{"Message":"sensitive data"}`,
			wantErr: service.ErrPhoneCodeDelivery, want: smslog.ProviderResult{Category: "invalid_response", HTTPStatus: 200}},
		{name: "certificate", untrusted: true, wantErr: service.ErrPhoneCodeDelivery, want: smslog.ProviderResult{Category: "tls"}},
		{name: "connection refused", refused: true, wantErr: service.ErrPhoneCodeDelivery, want: smslog.ProviderResult{Category: "transport"}},
		{name: "deadline", timeout: true, wantErr: service.ErrPhoneCodeDelivery, want: smslog.ProviderResult{Category: "timeout"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !validTestSDKRequest(r) {
					t.Error("SDK request shape or signature differs from SendSms RPC V3")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if tc.timeout {
					<-r.Context().Done()
					return
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			s, err := NewSender(Config{SignName: "测试签名", RegistrationTemplate: "SMS_1000", CodeParameter: "code"},
				[]byte(`{"access_key_id":"testAccessKey123","access_key_secret":"test-secret"}`))
			if err != nil {
				t.Fatal(err)
			}
			client := s.(*sender).client.(*openapi.Client)
			client.Endpoint = dara.String(strings.TrimPrefix(server.URL, "https://"))
			if tc.refused {
				listener, err := net.Listen("tcp4", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				client.Endpoint = dara.String(listener.Addr().String())
				_ = listener.Close()
			}
			if !tc.untrusted {
				client.Ca = dara.String(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})))
			}
			ctx := context.Background()
			if tc.timeout {
				deadline, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
				defer cancel()
				ctx = deadline
			}
			got, err := s.SendPhoneCode(ctx, service.PhoneRegistration, "+8619900000123", "012345")
			if got != tc.want || !errors.Is(err, tc.wantErr) {
				t.Fatalf("result category/code/status = %q/%q/%d, want %q/%q/%d, matches expected error: %v",
					got.Category, got.Code, got.HTTPStatus, tc.want.Category, tc.want.Code, tc.want.HTTPStatus, errors.Is(err, tc.wantErr))
			}
			if err != nil && strings.Contains(err.Error(), "sensitive data") {
				t.Fatal("raw provider error escaped the SDK adapter")
			}
			if tc.wantReason != "" {
				var rejection *service.PhoneCodeRejection
				if !errors.As(err, &rejection) || rejection.Reason != tc.wantReason {
					t.Fatalf("want typed rejection with reason %q", tc.wantReason)
				}
			}
		})
	}
}

func validTestSDKRequest(r *http.Request) bool {
	query := r.URL.Query()
	bodyHash := sha256.Sum256(nil)
	if r.Method != http.MethodPost || r.URL.Path != "/" || r.ContentLength != 0 ||
		r.Header.Get("x-acs-action") != "SendSms" || r.Header.Get("x-acs-version") != "2017-05-25" ||
		r.Header.Get("x-acs-date") == "" || r.Header.Get("x-acs-signature-nonce") == "" ||
		r.Header.Get("x-acs-content-sha256") != hex.EncodeToString(bodyHash[:]) ||
		len(query) != 4 || query.Get("PhoneNumbers") != "+8619900000123" || query.Get("SignName") != "测试签名" ||
		query.Get("TemplateCode") != "SMS_1000" || query.Get("TemplateParam") != `{"code":"012345"}` {
		return false
	}

	auth, ok := strings.CutPrefix(r.Header.Get("Authorization"), "ACS3-HMAC-SHA256 Credential=testAccessKey123,SignedHeaders=")
	signed, signature, split := strings.Cut(auth, ",Signature=")
	headers := strings.Split(signed, ";")
	if !ok || !split || !slices.IsSorted(headers) || !slices.Contains(headers, "host") ||
		!slices.Contains(headers, "x-acs-action") || !slices.Contains(headers, "x-acs-content-sha256") ||
		!slices.Contains(headers, "x-acs-date") || !slices.Contains(headers, "x-acs-signature-nonce") ||
		!slices.Contains(headers, "x-acs-version") {
		return false
	}
	var canonicalHeaders strings.Builder
	for _, header := range headers {
		value := r.Header.Get(header)
		if header == "host" {
			value = r.Host
		}
		canonicalHeaders.WriteString(header + ":" + strings.TrimSpace(value) + "\n")
	}
	canonical := "POST\n/\n" + strings.ReplaceAll(query.Encode(), "+", "%20") + "\n" +
		canonicalHeaders.String() + "\n" + signed + "\n" + hex.EncodeToString(bodyHash[:])
	hash := sha256.Sum256([]byte(canonical))
	mac := hmac.New(sha256.New, []byte("test-secret"))
	_, _ = mac.Write([]byte("ACS3-HMAC-SHA256\n" + hex.EncodeToString(hash[:])))
	return hmac.Equal([]byte(signature), []byte(hex.EncodeToString(mac.Sum(nil))))
}

// expireAfterAcceptance exercises the exact handoff where the SDK has
// accepted the submission but the send context expires before Redis writes.
type expireAfterAcceptance struct{ service.PhoneCodeSender }

func (s expireAfterAcceptance) SendPhoneCode(ctx context.Context, purpose service.PhoneCodePurpose, phone, code string) (smslog.ProviderResult, error) {
	result, err := s.PhoneCodeSender.SendPhoneCode(ctx, purpose, phone, code)
	if err == nil {
		<-ctx.Done()
	}
	return result, err
}

func TestSDKDeliveryHandoffWithRedis(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	defer rdb.Close()
	for _, disconnected := range []bool{false, true} {
		name := "accepted at deadline"
		if disconnected {
			name = "disconnect after request"
		}
		t.Run(name, func(t *testing.T) {
			var requests atomic.Int32
			observed := make(chan string, 4)
			endpoint := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				var param struct{ Code string }
				if err := json.Unmarshal([]byte(r.URL.Query().Get("TemplateParam")), &param); err != nil {
					t.Errorf("decode submitted code: %v", err)
				}
				observed <- param.Code
				if disconnected {
					conn, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Errorf("disconnect local TLS endpoint: %v", err)
						return
					}
					_ = conn.Close()
					return
				}
				time.Sleep(800 * time.Millisecond)
				_, _ = io.WriteString(w, `{"Code":"OK"}`)
			}))
			defer endpoint.Close()
			s, err := NewSender(Config{SignName: "测试签名", RegistrationTemplate: "SMS_1000", CodeParameter: "code"},
				[]byte(`{"access_key_id":"fixture-key","access_key_secret":"fixture-secret"}`))
			if err != nil {
				t.Fatal(err)
			}
			client := s.(*sender).client.(*openapi.Client)
			client.Endpoint = dara.String(strings.TrimPrefix(endpoint.URL, "https://"))
			client.Ca = dara.String(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: endpoint.Certificate().Raw})))
			codes, err := service.NewPhoneCodes(cache.NewPhoneCodeStore(rdb), []byte("isolated-sdk-redis-fixture:"+time.Now().String()))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
			defer cancel()
			const phone = "+8619900000123"
			got := codes.Deliver(ctx, expireAfterAcceptance{s}, service.PhoneRegistration, phone)
			if count := requests.Load(); count != 1 {
				t.Fatalf("SDK request count = %d; want exactly one", count)
			}
			code := <-observed
			err = codes.Consume(context.Background(), service.PhoneRegistration, phone, code, "192.0.2.99")
			if disconnected {
				if got.Status != smslog.Unconfirmed || got.Reason != "submission_unconfirmed" || !errors.Is(err, service.ErrInvalidCode) {
					t.Fatalf("disconnect recorded as %+v, verify err = %v", got, err)
				}
			} else if got.Status != smslog.Accepted || got.Reason != "" || err != nil {
				t.Fatalf("accepted at deadline recorded as %+v, verify err = %v", got, err)
			}
		})
	}
}
