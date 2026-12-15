package admin

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	casbin "github.com/casbin/casbin/v3"
	casbinmodel "github.com/casbin/casbin/v3/model"
	"github.com/gin-gonic/gin"
)

func TestMQTTPublishFailureReturnsGuidanceBeforeDatabaseWrite(t *testing.T) {
	for _, namespace := range []string{"device-server", "user-server", "voip-server", "call-server", "recognition-server"} {
		t.Run(namespace, func(t *testing.T) { checkMQTTPublishFailure(t, namespace) })
	}
}
func checkMQTTPublishFailure(t *testing.T, namespace string) {
	model, err := casbinmodel.NewModelFromString(rbacModel)
	if err != nil {
		t.Fatal(err)
	}
	enforcer, err := casbin.NewEnforcer(model)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enforcer.AddPolicy("operator", "config.secret.write"); err != nil {
		t.Fatal(err)
	}
	if _, err := enforcer.AddGroupingPolicy(subjectForUser(1), "operator"); err != nil {
		t.Fatal(err)
	}

	probe := &recordingMQTTProbe{err: errors.New("dial tcp 10.0.0.8:1883: connection refused")}
	configs := NewConfigService(nil, DefaultConfigRegistry(), nil)
	server := &HTTPServer{
		access:       &AccessController{e: enforcer},
		configs:      configs,
		configTester: NewConfigTester(configs, probe),
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.PUT("/:namespace/:config_key", func(c *gin.Context) {
		c.Set(identityKey, AccessIdentity{UserID: 1, Roles: []string{"operator"}})
		server.putConfig(c)
	})

	body := `{"value":{"broker":"mqtt://broker.internal:1883","auth_mode":"username","username":"usersrv","client_id":""},"secrets":{"password":"secret"},"reason":"verify before publish","confirm":true}`
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPut, "/"+namespace+"/mqtt.connection", strings.NewReader(body)))

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	response := recorder.Body.String()
	for _, want := range []string{"MQTT 连接或认证测试失败", "suggestions", "TLS"} {
		if !strings.Contains(response, want) {
			t.Fatalf("response has no actionable %q guidance: %s", want, response)
		}
	}
	for _, leaked := range []string{"10.0.0.8", "broker.internal", "connection refused", "secret"} {
		if strings.Contains(response, leaked) {
			t.Fatalf("response leaked %q: %s", leaked, response)
		}
	}
}

func TestRecognitionStorageTestFailureReturnsStorageGuidance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := &HTTPServer{}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/admin/configs/recognition-server/recognition.storage/test", nil)

	server.writeConfigTestError(c, "recognition-server", "recognition.storage", &configConnectionTestError{
		cause: errors.New("对象存储删除探测失败，请检查 DeleteObject 权限"),
	})

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "对象存储删除探测失败，请检查 DeleteObject 权限") || !strings.Contains(body, "DeleteObject") {
		t.Fatalf("missing storage error guidance: %s", body)
	}
	if strings.Contains(body, "MQTT") {
		t.Fatalf("recognition storage failure must not show MQTT guidance: %s", body)
	}
}

func TestOSSConfigFieldLabelsAreUnified(t *testing.T) {
	otaFields := defaultConfigFields("system", "ota.storage")
	recFields := defaultConfigFields("recognition-server", "recognition.storage")
	labelByKey := func(fields []ConfigFieldDefinition) map[string]string {
		out := make(map[string]string, len(fields))
		for _, f := range fields {
			out[strings.Join(f.Path, ".")] = f.Label
		}
		return out
	}
	otaLabels, recLabels := labelByKey(otaFields), labelByKey(recFields)
	for _, key := range []string{"endpoint", "region", "bucket", "access_key_id", "access_key_secret", "key_prefix", "force_path_style"} {
		if otaLabels[key] == "" || otaLabels[key] != recLabels[key] {
			t.Fatalf("OSS field %q label mismatch: ota=%q recognition=%q", key, otaLabels[key], recLabels[key])
		}
	}
}
