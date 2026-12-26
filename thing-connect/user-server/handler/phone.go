package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/text/language"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/service"
)

type phoneCredentials struct {
	Phone             string          `json:"phone"`
	Password          string          `json:"password"`
	Code              string          `json:"code"`
	RegistrationToken string          `json:"registration_token"`
	Captcha           *captchaPayload `json:"captcha"`
}

func RegisterPhone(r *gin.Engine, auth *service.PhoneAuth) {
	phone := r.Group("/v1/user/phone")
	registration := phone.Group("", requirePhoneRegistrationLanguage)
	requestCode := func(purpose service.PhoneCodePurpose) gin.HandlerFunc {
		return func(c *gin.Context) {
			var req phoneCredentials
			if !bindPhoneCredentials(c, &req) {
				return
			}
			tok := makeCaptchaToken(req.Captcha, "", "", "")
			tok.UserIP = c.ClientIP()
			tok.UserUA = c.Request.UserAgent()
			if err := auth.RequestCode(c.Request.Context(), purpose, req.Phone, tok); err != nil {
				sendCodeError(c, err)
				return
			}
			apiresp.OK(c, nil)
		}
	}
	registration.POST("/send-code", requestCode(service.PhoneRegistration))
	phone.POST("/password-reset/send-code", requestCode(service.PhonePasswordReset))
	registration.POST("/register/verify-code", func(c *gin.Context) {
		var req phoneCredentials
		if !bindPhoneCredentials(c, &req) {
			return
		}
		token, err := auth.VerifyRegistration(c.Request.Context(), req.Phone, req.Code, c.ClientIP())
		writeRegistrationGrant(c, token, err)
	})
	registration.POST("/register", func(c *gin.Context) {
		var req phoneCredentials
		if !bindPhoneCredentials(c, &req) {
			return
		}
		if req.RegistrationToken != "" {
			if req.Code != "" {
				apiresp.BadParam(c, "请提供验证码或注册凭证，两者仅填一项")
				return
			}
			token, id, err := auth.RegisterVerified(c.Request.Context(), req.Phone, req.Password, req.RegistrationToken, c.ClientIP())
			writeUserSession(c, token, id, err)
			return
		}
		token, id, err := auth.Register(c.Request.Context(), req.Phone, req.Password, req.Code, c.ClientIP())
		writeUserSession(c, token, id, err)
	})
	phone.POST("/login", func(c *gin.Context) {
		var req phoneCredentials
		if !bindPhoneCredentials(c, &req) {
			return
		}
		tok := makeCaptchaToken(req.Captcha, "", "", "")
		tok.UserIP = c.ClientIP()
		tok.UserUA = c.Request.UserAgent()
		token, id, err := auth.Login(c.Request.Context(), req.Phone, req.Password, tok)
		writeUserSession(c, token, id, err)
	})
	phone.POST("/password-reset", func(c *gin.Context) {
		var req phoneCredentials
		if !bindPhoneCredentials(c, &req) {
			return
		}
		if err := auth.ResetPassword(c.Request.Context(), req.Phone, req.Password, req.Code, c.ClientIP()); err != nil {
			apiresp.FromError(c, err)
			return
		}
		apiresp.OK(c, nil)
	})
}

func requirePhoneRegistrationLanguage(c *gin.Context) {
	tags, _, err := language.ParseAcceptLanguage(c.GetHeader("Accept-Language"))
	if err != nil {
		c.Abort()
		apiresp.BadParam(c, "Accept-Language 格式无效，请检查语言设置")
		return
	}
	if len(tags) > 0 {
		primary := tags[0].String()
		if primary == "en" || strings.HasPrefix(primary, "en-") {
			c.Abort()
			apiresp.Fail(c, http.StatusBadRequest, apiresp.CodeEmailRequired, "请输入有效的邮箱地址")
			return
		}
	}
	c.Next()
}

func bindPhoneCredentials(c *gin.Context, req *phoneCredentials) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		apiresp.BadParam(c, "请求参数格式错误，请检查必填字段和字段类型")
		return false
	}
	return true
}

func writeUserSession(c *gin.Context, token string, id int64, err error) {
	if err != nil {
		apiresp.FromError(c, err)
		return
	}
	apiresp.OK(c, gin.H{"token": token, "user_id": id})
}
