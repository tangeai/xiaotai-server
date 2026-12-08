// Package aliyun submits verification SMS through the Alibaba Cloud SDK.
package aliyun

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"

	"thing-connect/internal/service"
	"thing-connect/internal/smslog"
)

const ConfigKey = "sms.aliyun"
const DefaultConfig = `{"enabled":false,"sign_name":"","registration_template":"","reset_template":"","code_parameter":"code"}`
const reasonPermissionDenied = "provider_permission_denied"

var templateCode = regexp.MustCompile(`^SMS_[0-9]+$`)
var parameterName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,31}$`)
var requestIDPattern = regexp.MustCompile(`(?i)^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$`)
var bizIDPattern = regexp.MustCompile(`^[0-9]{16,30}(\^[0-9]{1,30})?$`)
var sdkDebugEnabled = strings.Contains(","+os.Getenv("DEBUG")+",", ",dara,")

type Config struct {
	Enabled              bool   `json:"enabled"`
	SignName             string `json:"sign_name"`
	RegistrationTemplate string `json:"registration_template"`
	ResetTemplate        string `json:"reset_template"`
	CodeParameter        string `json:"code_parameter"`
}

type credentials struct {
	AccessKeyID     string `json:"access_key_id"`
	AccessKeySecret string `json:"access_key_secret"`
}

func ParseConfig(raw json.RawMessage) (Config, error) {
	var cfg Config
	if !decodeObject(raw, &cfg) {
		return Config{}, errors.New("短信配置格式无效")
	}
	if cfg.Enabled && (strings.TrimSpace(cfg.SignName) == "" || !templateCode.MatchString(cfg.RegistrationTemplate) || !templateCode.MatchString(cfg.ResetTemplate) || !parameterName.MatchString(cfg.CodeParameter)) {
		return Config{}, errors.New("启用短信前请填写已审核的短信签名、注册和找回模板编号及验证码变量名")
	}
	return cfg, nil
}

func ValidateCredentials(raw json.RawMessage) error {
	_, err := parseCredentials(raw)
	return err
}

func parseCredentials(raw json.RawMessage) (credentials, error) {
	var secret credentials
	if !decodeObject(raw, &secret) || strings.TrimSpace(secret.AccessKeyID) == "" || strings.TrimSpace(secret.AccessKeySecret) == "" {
		return credentials{}, errors.New("启用短信前请填写阿里云 AccessKey ID 和 AccessKey Secret")
	}
	return secret, nil
}

func decodeObject(raw json.RawMessage, target any) bool {
	if trimmed := bytes.TrimSpace(raw); len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target) == nil && decoder.Decode(new(any)) == io.EOF
}

type smsClient interface {
	CallApiWithCtx(context.Context, *openapi.Params, *openapi.OpenApiRequest, *dara.RuntimeOptions) (map[string]interface{}, error)
}

type sender struct {
	client smsClient
	config Config
}

type responseStatusKey struct{}

// The SDK parses error bodies before making their status available. Capture
// it at the HTTP boundary so an intermediary's non-JSON error is identifiable.
type smsHTTPClient struct {
	once   sync.Once
	client *http.Client
}

func (c *smsHTTPClient) Call(req *http.Request, transport *http.Transport) (*http.Response, error) {
	c.once.Do(func() {
		transport.IdleConnTimeout = 30 * time.Second
		c.client = &http.Client{
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	})
	res, err := c.client.Do(req)
	if res != nil {
		if status, ok := req.Context().Value(responseStatusKey{}).(*int); ok {
			*status = res.StatusCode
		}
	}
	return res, err
}

func NewSender(cfg Config, raw json.RawMessage) (service.PhoneCodeSender, error) {
	if sdkDebugEnabled {
		return nil, errors.New("请关闭阿里云 SDK 的 dara 请求调试后启用短信")
	}
	secret, err := parseCredentials(raw)
	if err != nil {
		return nil, err
	}
	client, err := openapi.NewClient(&openapi.Config{
		AccessKeyId: dara.String(strings.TrimSpace(secret.AccessKeyID)), AccessKeySecret: dara.String(strings.TrimSpace(secret.AccessKeySecret)),
		Endpoint: dara.String("dysmsapi.aliyuncs.com"), HttpClient: &smsHTTPClient{},
	})
	if err != nil {
		return nil, errors.New("初始化阿里云短信客户端失败")
	}
	// Preserve the SDK's typed status, code and request ID until they can be sanitized.
	client.DisableSDKError = dara.Bool(true)
	return &sender{client: client, config: cfg}, nil
}

func (s *sender) SendPhoneCode(ctx context.Context, purpose service.PhoneCodePurpose, phone, code string) (smslog.ProviderResult, error) {
	template := s.config.RegistrationTemplate
	if purpose == service.PhonePasswordReset {
		template = s.config.ResetTemplate
	}
	parameter, err := json.Marshal(map[string]string{s.config.CodeParameter: code})
	if err != nil {
		return smslog.ProviderResult{}, service.ErrPhoneCodeDelivery
	}
	params := &openapi.Params{Action: dara.String("SendSms"), Version: dara.String("2017-05-25"), Protocol: dara.String("HTTPS"),
		Pathname: dara.String("/"), Method: dara.String("POST"), AuthType: dara.String("AK"),
		BodyType: dara.String("json"), ReqBodyType: dara.String("formData"), Style: dara.String("RPC")}
	request := &openapi.OpenApiRequest{Query: map[string]*string{
		"PhoneNumbers": dara.String(phone), "SignName": dara.String(s.config.SignName),
		"TemplateCode": dara.String(template), "TemplateParam": dara.String(string(parameter)),
	}}
	var status int
	result, err := s.client.CallApiWithCtx(context.WithValue(ctx, responseStatusKey{}, &status), params, request, &dara.RuntimeOptions{})
	if err != nil {
		provider := sdkFailure(err)
		if status != 0 {
			provider.HTTPStatus = httpStatus(status)
			if status < http.StatusOK || status >= http.StatusMultipleChoices {
				provider.Category = "http"
			}
		}
		reason := rejectionReason(provider.Code)
		if provider.HTTPStatus >= http.StatusBadRequest && provider.HTTPStatus < http.StatusInternalServerError &&
			reason != "provider_rejected" {
			return provider, &service.PhoneCodeRejection{Reason: reason}
		}
		return provider, service.ErrPhoneCodeDelivery
	}
	body, _ := result["body"].(map[string]interface{})
	codeResult, _ := body["Code"].(string)
	requestID, _ := body["RequestId"].(string)
	bizID, _ := body["BizId"].(string)
	provider := smslog.ProviderResult{
		Code: safeProviderCode(codeResult), HTTPStatus: httpStatus(status),
		RequestIDFingerprint: fingerprint(requestIDPattern, requestID),
		BizIDFingerprint:     fingerprint(bizIDPattern, bizID),
	}
	switch {
	case status != 0 && (status < http.StatusOK || status >= http.StatusMultipleChoices):
		provider.Category = "http"
		return provider, service.ErrPhoneCodeDelivery
	case codeResult == "":
		provider.Category = "invalid_response"
		return provider, service.ErrPhoneCodeDelivery
	case codeResult != "OK":
		provider.Category = "rejected"
		return provider, &service.PhoneCodeRejection{Reason: rejectionReason(codeResult)}
	default:
		provider.Category = "accepted"
		return provider, nil
	}
}

func sdkFailure(err error) smslog.ProviderResult {
	var response dara.ResponseError
	if errors.As(err, &response) {
		provider := smslog.ProviderResult{
			Category: "sdk", Code: safeProviderCode(dara.StringValue(response.GetCode())),
			HTTPStatus: httpStatus(dara.IntValue(response.GetStatusCode())),
		}
		if provider.HTTPStatus != 0 {
			provider.Category = "http"
		}
		var identified interface{ GetRequestId() *string }
		if errors.As(err, &identified) {
			provider.RequestIDFingerprint = fingerprint(requestIDPattern, dara.StringValue(identified.GetRequestId()))
		}
		return provider
	}
	var netErr net.Error
	var certErr *tls.CertificateVerificationError
	var recordErr tls.RecordHeaderError
	var alert tls.AlertError
	var rootsErr x509.SystemRootsError
	var syntaxErr *json.SyntaxError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return smslog.ProviderResult{Category: "timeout"}
	case errors.Is(err, context.Canceled):
		return smslog.ProviderResult{Category: "canceled"}
	case errors.As(err, &certErr), errors.As(err, &recordErr), errors.As(err, &alert), errors.As(err, &rootsErr):
		return smslog.ProviderResult{Category: "tls"}
	case errors.As(err, &syntaxErr):
		return smslog.ProviderResult{Category: "invalid_response"}
	case netErr != nil, errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return smslog.ProviderResult{Category: "transport"}
	default:
		return smslog.ProviderResult{Category: "sdk"}
	}
}

func httpStatus(status int) int {
	if status < 100 || status > 599 {
		return 0
	}
	return status
}

func fingerprint(pattern *regexp.Regexp, id string) string {
	if !pattern.MatchString(id) {
		return ""
	}
	hash := sha256.Sum256([]byte(id))
	return hex.EncodeToString(hash[:16])
}

// The provider can echo request data in error fields. Only known codes
// may leave the adapter, even when an unknown value looks like a code.
func safeProviderCode(code string) string {
	if rejectionReason(code) != "provider_rejected" {
		return code
	}
	switch code {
	case "":
		return ""
	case "OK", "MissingParameter", "InvalidParameter", "InvalidParameter.PhoneNumbers", "InvalidParameter.TemplateParam",
		"Throttling", "Throttling.User", "Throttling.Api", "InternalError", "ServiceUnavailable",
		"isv.SMS_CONTENT_ILLEGAL", "isv.SMS_TEMPLATE_MISMATCH",
		"isv.BLACK_KEY_CONTROL_LIMIT", "isv.MOBILE_IN_BLACKLIST", "isv.SMS_ACCOUNT_ABNORMAL", "isv.SEND_FAIL",
		"isv.INVALID_JSON_PARAM", "isv.PARAM_LENGTH_LIMIT", "isv.PARAM_NOT_SUPPORT_URL", "isv.PRODUCT_UN_SUBSCRIPT",
		"isv.PRODUCT_UNSUBSCRIBE", "isv.ACCOUNT_NOT_EXISTS", "isv.ACCOUNT_ABNORMAL", "isp.SYSTEM_ERROR":
		return code
	default:
		return "unrecognized"
	}
}

func rejectionReason(code string) string {
	switch code {
	case "NoPermission", "Forbidden", "Forbidden.RAM", "Forbidden.NoPermission", "AccessDenied", "isv.RAM_PERMISSION_DENY":

		return reasonPermissionDenied
	case "InvalidCredentials", "InvalidAccessKeyId.NotFound", "InvalidAccessKeyId",
		"SignatureDoesNotMatch", "IncompleteSignature", "InvalidSignature", "InvalidTimeStamp.Expired":
		return "provider_auth_invalid"
	case "isv.BUSINESS_LIMIT_CONTROL", "isv.SMS_COUNT_CONTROL", "isv.DAY_LIMIT_CONTROL":
		return "provider_frequency_limit"
	case "isv.SMS_TEMPLATE_ILLEGAL", "isv.TEMPLATE_MISSING_PARAMETERS", "isv.INVALID_PARAMETERS":
		return "provider_template_invalid"
	case "isv.SMS_SIGNATURE_ILLEGAL":
		return "provider_signature_invalid"
	case "isv.AMOUNT_NOT_ENOUGH", "isv.OUT_OF_SERVICE":
		return "provider_account_unavailable"
	case "isv.MOBILE_NUMBER_ILLEGAL", "isv.MOBILE_COUNT_OVER_LIMIT":
		return "provider_number_invalid"
	default:
		return "provider_rejected"
	}
}
