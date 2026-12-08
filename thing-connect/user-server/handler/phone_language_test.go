package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/apiresp"
)

func TestEnglishPhoneRegistrationStopsBeforeDependencies(t *testing.T) {
	r := gin.New()
	RegisterPhone(r, nil)
	tests := []struct{ path, body string }{
		{"/send-code", `{"phone":"+8619900000123"}`},
		{"/register/verify-code", `{"phone":"+8619900000123","code":"123456"}`},
		{"/register", `{"phone":"+8619900000123","password":"fixture","code":"123456"}`},
		{"/register", `{"phone":"+8619900000123","password":"fixture","registration_token":"fixture"}`},
	}
	for _, test := range tests {
		for _, locale := range []string{"en", "en-US", "EN-gb", "en-Latn-AU,zh-CN;q=0.9", "zh-CN;q=0.5,en;q=0.9"} {
			request := httptest.NewRequest(http.MethodPost, "/v1/user/phone"+test.path, strings.NewReader(test.body))
			request.Header.Set("Accept-Language", locale)
			response := httptest.NewRecorder()
			r.ServeHTTP(response, request)
			var body apiresp.JSON
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if response.Code != http.StatusBadRequest || body.Code != apiresp.CodeEmailRequired ||
				body.Msg != "请输入有效的邮箱地址" {
				t.Errorf("%s (%q) returned %d, %v", test.path, locale, response.Code, body)
			}
		}
	}
}

func TestPhoneLanguagePreservesOtherRoutesAndLocales(t *testing.T) {
	r := gin.New()
	RegisterPhone(r, nil)
	for _, test := range []struct{ path, locale string }{
		{"/send-code", ""},
		{"/send-code", "zh-CN,en;q=0.8"},
		{"/send-code", "en;q=0"},
		{"/send-code", "*"},
		{"/send-code", "fr-FR,en;q=0.9"},
		{"/send-code", "ja-JP"},
		{"/register/verify-code", "zh-CN"},
		{"/register", "zh-CN"},
		{"/login", "en"},
		{"/password-reset/send-code", "en"},
		{"/password-reset", "en"},
	} {
		request := httptest.NewRequest(http.MethodPost, "/v1/user/phone"+test.path, strings.NewReader("{"))
		request.Header.Set("Accept-Language", test.locale)
		response := httptest.NewRecorder()
		r.ServeHTTP(response, request)
		var body apiresp.JSON
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusBadRequest || body.Code != 40000 {
			t.Errorf("%s (%q) returned %d, %v", test.path, test.locale, response.Code, body)
		}
	}
}

func TestMalformedPhoneRegistrationLanguage(t *testing.T) {
	r := gin.New()
	RegisterPhone(r, nil)
	for _, path := range []string{"/send-code", "/register/verify-code", "/register"} {
		req := httptest.NewRequest(http.MethodPost, "/v1/user/phone"+path, strings.NewReader("{}"))
		req.Header.Set("Accept-Language", "en-US, ;q=invalid")
		res := httptest.NewRecorder()
		r.ServeHTTP(res, req)
		var body apiresp.JSON
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if res.Code != http.StatusBadRequest || body.Code != 40000 || !strings.Contains(body.Msg, "Accept-Language") {
			t.Fatalf("%s returned %d, %v", path, res.Code, body)
		}
	}
}
