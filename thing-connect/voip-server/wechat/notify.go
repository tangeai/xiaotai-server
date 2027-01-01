package wechat

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/mqttc"
	internaltirtcapi "thing-connect/internal/tirtcapi"
	"thing-connect/internal/voip"
	"thing-connect/voip-server/tirtcapi"

	"github.com/gin-gonic/gin"
	guuid "github.com/google/uuid"
)

const (
	ErrCodeWxaUnexpectedEvent    = 2
	ErrCodeWxaAppNotConfigured   = 3
	ErrCodeWxaUnexpectedAction   = 4
	ErrCodeWxaInvalidSignature   = 5
	ErrCodeWxaInvalidBody        = 9
	ErrCodeWxaPushToDeviceFailed = 10
)

// MQTTPublisher publishes a message to a device's down topic.
type MQTTPublisher interface {
	PublishContext(ctx context.Context, topic string, qos byte, payload any) error
}

// DeviceProfileGetter fetches the device context needed by an incoming call.
type DeviceProfileGetter interface {
	GetDeviceProfile(ctx context.Context, deviceID string) (string, error)
	GetDeviceVoipContactRemark(ctx context.Context, deviceID, wxOpenID, wxAppID string) (string, error)
}

type RoomAuthorizer interface {
	AuthorizeVoipRoom(ctx context.Context, device, openid, app, room, callID, from string, shared bool) error
}

func authorizeRoom(ctx context.Context, profiler DeviceProfileGetter, app, device string, m *voipMessage) error {
	authorizer, ok := profiler.(RoomAuthorizer)
	if !ok {
		return nil
	}
	var callID, from string
	var shared bool
	if m.PayloadData != nil {
		callID, from, shared = m.PayloadData.ID, m.PayloadData.From, m.PayloadData.Shared
	}
	return authorizer.AuthorizeVoipRoom(ctx, device, m.OpenID, app, m.RoomID, callID, from, shared)
}

// DeviceOnlineChecker is optional. An offline device cannot receive a
// non-retained call notification, even when publishing to the broker succeeds.
type DeviceOnlineChecker interface {
	IsDeviceOnline(ctx context.Context, deviceID string) bool
}

// NotificationDeduper is optional. Implementations prevent WeChat retries from
// creating duplicate TiRTC sessions and duplicate call_incoming messages.
type NotificationDeduper interface {
	AcquireVoipNotification(ctx context.Context, wxAppID, roomID, owner string) (bool, error)
	IsVoipNotificationComplete(ctx context.Context, wxAppID, roomID string) (bool, error)
	BeginVoipPublish(ctx context.Context, app, room, owner string) error
	CompleteVoipNotification(ctx context.Context, wxAppID, roomID, owner string) error
	ReleaseVoipNotification(ctx context.Context, wxAppID, roomID, owner string, sending bool)
}

type reservedPublisher struct {
	publisher          MQTTPublisher
	deduper            NotificationDeduper
	app, room, owner   string
	sending, uncertain bool
}

func (p *reservedPublisher) PublishContext(ctx context.Context, topic string, qos byte, payload any) error {
	if err := p.deduper.BeginVoipPublish(ctx, p.app, p.room, p.owner); err != nil {
		return err
	}
	p.sending = true
	if err := ctx.Err(); err != nil {
		return err
	}
	err := p.publisher.PublishContext(ctx, topic, qos, payload)
	p.uncertain = err != nil && !mqttc.PublishRejectedBeforeSend(err)
	return err
}

func (p *reservedPublisher) complete(parent context.Context) {
	for attempt := 0; attempt < 2; attempt++ {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), time.Second)
		err := p.deduper.CompleteVoipNotification(ctx, p.app, p.room, p.owner)
		cancel()
		if err == nil {
			return
		}
		slog.WarnContext(parent, "voip notify mark complete failed", "attempt", attempt+1)
	}
	// Never release after publish. The sending marker still suppresses replays.
}

// OutgoingCallGuardReleaser is optional. A successful room notification means
// the device's outbound HTTP request is no longer a duplicate in flight.
type OutgoingCallGuardReleaser interface {
	ReleaseOutgoingCallGuards(ctx context.Context, wxAppID, deviceID, wxOpenID, callID string)
}

// WxAppCfg 单个微信小程序配置，由调用方从配置中传入。
type WxAppCfg struct {
	AppID          string
	AppSecret      string
	Token          string
	EncodingAESKey string
	ModelID        string
}

// TirtcServerCfg tirtc-server-api 配置。
type TirtcServerCfg struct {
	BaseURL   string
	AccessID  string
	AppID     string
	SecretKey string
}

type voipCallPayload struct {
	ID       string `json:"id"`
	From     string `json:"from"`
	To       string `json:"to"`
	RoomType string `json:"room_type"`
	Shared   bool   `json:"device_share_call"`
}

type voipMessage struct {
	XMLName         xml.Name `xml:"xml"`
	ToUserName      string
	FromUserName    string
	CreateTime      int64
	MsgType         string
	Event           string
	Action          string
	Payload         string
	RoomID          string `xml:"RoomId"`
	SessionKey      string
	ServerToken     string
	ModelID         string `xml:"ModelId"`
	Sn              string
	OpenID          string           `xml:"-"`
	PayloadData     *voipCallPayload `xml:"-"`
	payloadEncoding string
}

func (m *voipMessage) isVoipNotify() bool {
	return m.MsgType == "event" && m.Event == "iot_voip_notify"
}

// rejectNotification keeps the response contract and records only fixed labels and
// structural metadata. Callback fields and downstream errors may contain secrets.
func rejectNotification(c *gin.Context, msg *voipMessage, code int, message, stage, reason string) {
	attrs := []slog.Attr{slog.String("stage", stage), slog.String("reason", reason), slog.Int("wechat_errcode", code)}
	if msg != nil {
		attrs = append(attrs, slog.Int("payload_bytes", len(msg.Payload)), slog.String("payload_encoding", msg.payloadEncoding),
			slog.Bool("payload_parsed", msg.PayloadData != nil))
		if p := msg.PayloadData; p != nil {
			attrs = append(attrs, slog.Bool("shared_flag", p.Shared), slog.Int("call_id_length", len(p.ID)),
				slog.Bool("from_matches_wechat_user", p.From != "" && p.From == msg.OpenID),
				slog.Bool("from_matches_device", p.From != "" && p.From == msg.Sn))
		}
	}
	slog.LogAttrs(c.Request.Context(), slog.LevelWarn, "voip notify rejected", attrs...)
	c.JSON(200, gin.H{"errcode": code, "errmsg": message})
}

type roomRecheckError struct{ error }

func (e roomRecheckError) Unwrap() error { return e.error }

// HandleNotification GET|POST /:wx_app_id 微信回调入口。
// proxyEndpointFor: 返回非空字符串时，将原始请求透传到该 endpoint，不做本地处理。
func HandleNotification(
	c *gin.Context,
	wxAppID string,
	appCfg WxAppCfg,
	tirtcCfg TirtcServerCfg,
	publisher MQTTPublisher,
	profiler DeviceProfileGetter,
	proxyEndpointFor func(deviceID string) string,
) {
	slog.InfoContext(c.Request.Context(), "voip notify received", "encrypted", c.Query("encrypt_type") == "aes")

	if echo := c.Query("echostr"); echo != "" {
		if !checkSignature(c.Query("signature"), appCfg.Token, c.Query("timestamp"), c.Query("nonce")) {
			rejectNotification(c, nil, ErrCodeWxaInvalidSignature, "签名无效", "verify_endpoint", "invalid_signature")
			return
		}
		c.String(200, echo)
		return
	}

	body, readErr := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	_ = c.Request.Body.Close()
	if readErr != nil {
		rejectNotification(c, nil, ErrCodeWxaInvalidBody, "读取回调请求体失败", "read_body", "read_error")
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	if len(bytes.TrimSpace(body)) == 0 {
		rejectNotification(c, nil, ErrCodeWxaInvalidBody, "回调请求体为空", "read_body", "empty_body")
		return
	}

	if !checkSignature(c.Query("signature"), appCfg.Token, c.Query("timestamp"), c.Query("nonce")) {
		rejectNotification(c, nil, ErrCodeWxaInvalidSignature, "签名无效", "verify_signature", "invalid_signature")
		return
	}
	msg, err := parsePostBody(c.Query("encrypt_type"), body, appCfg, wxAppID, c.Query("msg_signature"), c.Query("timestamp"), c.Query("nonce"))
	if err != nil {
		rejectNotification(c, nil, ErrCodeWxaInvalidBody, "解析回调请求体失败", "parse_body", "invalid_message")
		return
	}
	msg.OpenID = c.Query("openid")
	if p := msg.PayloadData; p != nil {
		if p.From == msg.Sn && p.To != "" {
			if msg.OpenID != "" && msg.OpenID != p.To {
				rejectNotification(c, msg, ErrCodeWxaUnexpectedAction, "呼叫接收身份不一致", "resolve_identity", "recipient_mismatch")
				return
			}
			msg.OpenID = p.To
		} else if msg.OpenID == "" && p.To == msg.Sn {
			msg.OpenID = p.From
		} else if msg.OpenID == "" {
			msg.OpenID = p.To
		}
	}
	if msg.OpenID == "" {
		msg.OpenID = msg.FromUserName
	}

	if !msg.isVoipNotify() {
		rejectNotification(c, msg, ErrCodeWxaUnexpectedEvent, "微信回调事件类型不正确，应为 iot_voip_notify", "validate_message", "unexpected_event")
		return
	}
	uuid := msg.Sn
	if msg.Action != "join_voip_room" {
		rejectNotification(c, msg, ErrCodeWxaUnexpectedAction, "微信回调 action 不正确，应为 join_voip_room", "validate_message", "unexpected_action")
		return
	}
	if proxyEndpointFor != nil && (msg.PayloadData == nil || !msg.PayloadData.Shared) {
		if endpoint := proxyEndpointFor(uuid); endpoint != "" {
			slog.InfoContext(c.Request.Context(), "voip notify proxying")
			proxyNotification(c, msg, endpoint, body)
			return
		}
	}
	if err := authorizeRoom(c.Request.Context(), profiler, wxAppID, uuid, msg); err != nil {
		if errors.Is(err, voip.ErrSharedCallUnavailable) {
			rejectNotification(c, msg, ErrCodeWxaUnexpectedAction, "微信通话授权已失效", "authorize_room", voip.RoomAuthorizationFailure(err))
		} else {
			rejectNotification(c, msg, ErrCodeWxaPushToDeviceFailed, "暂时无法确认微信通话授权", "authorize_room", voip.RoomAuthorizationFailure(err))
		}
		return
	}
	var reservation *reservedPublisher
	if candidate, ok := profiler.(NotificationDeduper); ok && msg.RoomID != "" {
		owner := guuid.NewString()
		acquired, acquireErr := candidate.AcquireVoipNotification(
			c.Request.Context(), wxAppID, msg.RoomID, owner,
		)
		if acquireErr != nil {
			rejectNotification(c, msg, ErrCodeWxaPushToDeviceFailed, "记录 VoIP 回调处理状态失败", "deduplicate", "reserve_error")
			return
		}
		if !acquired {
			complete, completeErr := candidate.IsVoipNotificationComplete(c.Request.Context(), wxAppID, msg.RoomID)
			if completeErr != nil {
				rejectNotification(c, msg, ErrCodeWxaPushToDeviceFailed, "查询 VoIP 回调处理状态失败", "deduplicate", "read_error")
				return
			}
			if complete {
				slog.InfoContext(c.Request.Context(), "voip notify completed duplicate ignored")
				c.JSON(200, gin.H{"errcode": 0, "errmsg": "ok"})
				return
			}
			rejectNotification(c, msg, ErrCodeWxaPushToDeviceFailed, "回调仍在处理中，请稍后重试", "deduplicate", "in_progress")
			return
		}
		reservation = &reservedPublisher{publisher: publisher, deduper: candidate, app: wxAppID, room: msg.RoomID, owner: owner}
		publisher = reservation
	}
	if err := pushJoinToDevice(c, appCfg, tirtcCfg, wxAppID, uuid, msg, publisher, profiler); err != nil {
		if reservation != nil && !reservation.uncertain {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), time.Second)
			reservation.deduper.ReleaseVoipNotification(ctx, wxAppID, msg.RoomID, reservation.owner, reservation.sending)
			cancel()
		}
		var recheck roomRecheckError
		if errors.Is(err, voip.ErrSharedCallUnavailable) {
			rejectNotification(c, msg, ErrCodeWxaUnexpectedAction, "微信通话授权已失效", "recheck_room", voip.RoomAuthorizationFailure(err))
			return
		}
		if errors.As(err, &recheck) {
			rejectNotification(c, msg, ErrCodeWxaPushToDeviceFailed, "向设备下发 VoIP 通知失败", "recheck_room", voip.RoomAuthorizationFailure(err))
			return
		}
		if errors.Is(err, tirtcapi.ErrMediaProfile) || errors.Is(err, deviceprofile.ErrVoIPVideoUnsupported) {
			rejectNotification(c, msg, ErrCodeWxaPushToDeviceFailed, err.Error(), "notify_device", "invalid_media_profile")
			return
		}
		rejectNotification(c, msg, ErrCodeWxaPushToDeviceFailed, "向设备下发 VoIP 通知失败", "notify_device", "delivery_error")
		return
	}
	if recorder, ok := profiler.(interface{ RecordIncomingCall(string) }); ok && (msg.PayloadData == nil || msg.PayloadData.From != uuid) {
		recorder.RecordIncomingCall(uuid)
	}
	if releaser, ok := profiler.(OutgoingCallGuardReleaser); ok {
		callID := ""
		if msg.PayloadData != nil {
			callID = msg.PayloadData.ID
		}
		releaser.ReleaseOutgoingCallGuards(
			c.Request.Context(), wxAppID, uuid, msg.OpenID, callID,
		)
	}
	if reservation != nil {
		reservation.complete(c.Request.Context())
	}
	slog.InfoContext(c.Request.Context(), "voip notify push to device ok")
	c.JSON(200, gin.H{"errcode": 0, "errmsg": "ok"})
}

// encryptedXMLMsg 安全模式下微信回调的 XML 消息体。
type encryptedXMLMsg struct {
	XMLName      xml.Name `xml:"xml"`
	ToUserName   string   `xml:"ToUserName"`
	EncryptedMsg string   `xml:"Encrypt"`
}

func parsePostBody(encryptType string, raw []byte, appCfg WxAppCfg, wxAppID, msgSignature, timestamp, nonce string) (*voipMessage, error) {
	if encryptType == "aes" {
		if appCfg.EncodingAESKey == "" {
			return nil, fmt.Errorf("wx_encoding_aes_key not configured")
		}
		if appCfg.Token == "" {
			return nil, fmt.Errorf("wx_token not configured")
		}
		var encXML encryptedXMLMsg
		if err := xml.Unmarshal(raw, &encXML); err != nil {
			return nil, fmt.Errorf("parse encrypted xml: %w", err)
		}
		genSig := wxSignature(appCfg.Token, timestamp, nonce, encXML.EncryptedMsg)
		if msgSignature != genSig {
			return nil, fmt.Errorf("invalid msg_signature")
		}
		_, rawXML, err := wxDecryptMsg(wxAppID, encXML.EncryptedMsg, appCfg.EncodingAESKey)
		if err != nil {
			return nil, fmt.Errorf("decrypt: %w", err)
		}
		var msg voipMessage
		if err := xml.Unmarshal(rawXML, &msg); err != nil {
			return nil, err
		}
		if err := parsePayload(&msg); err != nil {
			return nil, err
		}
		return &msg, nil
	}
	var msg voipMessage
	if err := xml.Unmarshal(raw, &msg); err != nil {
		return nil, err
	}
	if err := parsePayload(&msg); err != nil {
		return nil, err
	}
	return &msg, nil
}

// wxSignature 计算微信消息签名（含 EncryptedMsg 的四参数版本）。
func wxSignature(token, timestamp, nonce, encryptedMsg string) string {
	arr := []string{token, timestamp, nonce, encryptedMsg}
	sort.Strings(arr)
	h := sha1.Sum([]byte(strings.Join(arr, "")))
	return hex.EncodeToString(h[:])
}

// wxDecryptMsg 解密微信 AES-CBC 消息。
// aesKey 为 43 字节的 Base64 编码 EncodingAESKey。
func wxDecryptMsg(appID, encryptedMsg, encodingAESKey string) (random, rawXMLBytes []byte, err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("panic: %v", e)
		}
	}()
	if len(encodingAESKey) != 43 {
		return nil, nil, fmt.Errorf("encodingAESKey length must be 43")
	}
	key, err := base64.StdEncoding.DecodeString(encodingAESKey + "=")
	if err != nil {
		return nil, nil, fmt.Errorf("encodingAESKey decode error: %w", err)
	}
	if len(key) != 32 {
		return nil, nil, fmt.Errorf("encodingAESKey decoded length must be 32, got %d", len(key))
	}
	ciphertext, err := base64.StdEncoding.DecodeString(encryptedMsg)
	if err != nil {
		return nil, nil, fmt.Errorf("encryptedMsg base64 decode: %w", err)
	}
	const blockSize = 32
	if len(ciphertext) < blockSize || len(ciphertext)%blockSize != 0 {
		return nil, nil, fmt.Errorf("ciphertext length invalid: %d", len(ciphertext))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	plaintext := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, key[:16]).CryptBlocks(plaintext, ciphertext)

	amountToPad := int(plaintext[len(plaintext)-1])
	if amountToPad < 1 || amountToPad > blockSize {
		return nil, nil, fmt.Errorf("invalid pkcs7 padding: %d", amountToPad)
	}
	plaintext = plaintext[:len(plaintext)-amountToPad]
	if len(plaintext) <= 20 {
		return nil, nil, fmt.Errorf("plaintext too short after decrypt")
	}
	msgLen := int(plaintext[16])<<24 | int(plaintext[17])<<16 | int(plaintext[18])<<8 | int(plaintext[19])
	appIDOffset := 20 + msgLen
	if appIDOffset > len(plaintext) {
		return nil, nil, fmt.Errorf("msgLen %d exceeds plaintext", msgLen)
	}
	if string(plaintext[appIDOffset:]) != appID {
		return nil, nil, fmt.Errorf("appID mismatch in decrypted message")
	}
	return plaintext[:16], plaintext[20:appIDOffset], nil
}

func parsePayload(m *voipMessage) error {
	payload := strings.TrimSpace(m.Payload)
	if payload == "" {
		m.payloadEncoding = "none"
		return nil
	}
	m.payloadEncoding = "standard_base64"
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		m.payloadEncoding = "raw"
		raw = []byte(payload)
	}
	var p voipCallPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		// Older devices can send opaque payloads, so only calls that require
		// correlation data are rejected when it cannot be parsed.
		return nil
	}
	m.PayloadData = &p
	return nil
}

func checkSignature(got, token, timestamp, nonce string) bool {
	if token == "" {
		return false
	}
	arr := []string{token, timestamp, nonce}
	sort.Strings(arr)
	h := sha1.Sum([]byte(arr[0] + arr[1] + arr[2]))
	return strings.EqualFold(got, hex.EncodeToString(h[:]))
}

type voipRotationTrace struct {
	Direction         string
	DownVideoRotation string
	DownVideoMT       string
	VideoResMode      string
}

// buildVoipRotationTrace reads the final JSON representation sent to the
// TiRTC token service. It intentionally exposes only non-sensitive media
// fields so production diagnostics cannot leak room credentials or tokens.
func buildVoipRotationTrace(deviceID string, m *voipMessage, req tirtcapi.TokenWxvoipRequest) (voipRotationTrace, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return voipRotationTrace{}, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return voipRotationTrace{}, err
	}

	direction := "mini-program-to-device"
	if m != nil && m.PayloadData != nil && m.PayloadData.From == deviceID {
		direction = "device-to-mini-program"
	}
	trace := voipRotationTrace{
		Direction:         direction,
		DownVideoRotation: "omitted",
	}
	if raw, ok := fields["down_video_rotation"]; ok {
		trace.DownVideoRotation = string(bytes.TrimSpace(raw))
	}
	_ = json.Unmarshal(fields["down_video_mt"], &trace.DownVideoMT)
	_ = json.Unmarshal(fields["video_res_mode"], &trace.VideoResMode)
	return trace, nil
}

func pushJoinToDevice(c *gin.Context, appCfg WxAppCfg, tirtcCfg TirtcServerCfg, wxAppID, deviceID string, m *voipMessage, publisher MQTTPublisher, profiler DeviceProfileGetter) error {
	if tirtcCfg.BaseURL == "" || tirtcCfg.AccessID == "" || tirtcCfg.AppID == "" || tirtcCfg.SecretKey == "" {
		return fmt.Errorf("tirtc_server_api requires base_url, access_id, app_id, secret_key")
	}
	if strings.TrimSpace(appCfg.ModelID) == "" {
		return fmt.Errorf("wx_model_id is required for VoIP token")
	}
	modelID := strings.TrimSpace(appCfg.ModelID)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	if checker, ok := profiler.(DeviceOnlineChecker); ok &&
		!checker.IsDeviceOnline(ctx, deviceID) {
		return fmt.Errorf("device %s is offline", deviceID)
	}
	client := &http.Client{Timeout: 25 * time.Second}

	profileJSON, err := profiler.GetDeviceProfile(ctx, deviceID)
	if err != nil || profileJSON == "" {
		return fmt.Errorf("device %s has no media profile — call POST /v1/device/profile first", deviceID)
	}
	profile := json.RawMessage(profileJSON)
	roomType := "voice"
	if m.PayloadData != nil && (m.PayloadData.RoomType == "voice" || m.PayloadData.RoomType == "video") {
		roomType = m.PayloadData.RoomType
	} else {
		slog.DebugContext(ctx, "voip notify room type unknown, using legacy voice fallback")
	}
	if roomType == "video" {
		if err := deviceprofile.RequireVoIPVideo(profile); err != nil {
			return err
		}
	}
	if err := tirtcapi.ValidateMediaProfile(profile); err != nil {
		return err
	}
	voipReq := tirtcapi.TokenWxvoipRequest{
		Profile:        profile,
		VideoCall:      roomType == "video",
		WxSessionKey:   m.SessionKey,
		WxRoomID:       m.RoomID,
		WxSessionToken: m.ServerToken,
		WxAppID:        wxAppID,
		DeviceID:       deviceID,
		WxPayload:      m.Payload,
		WxModelID:      modelID,
	}
	if trace, traceErr := buildVoipRotationTrace(deviceID, m, voipReq); traceErr != nil {
		slog.WarnContext(ctx, "[DEBUG-voip-rotation] token.request trace failed")
	} else {
		slog.InfoContext(ctx, "[DEBUG-voip-rotation] token.request",
			"direction", trace.Direction,
			"down_video_rotation", trace.DownVideoRotation,
			"down_video_mt", trace.DownVideoMT,
			"video_res_mode", trace.VideoResMode,
		)
	}

	peerID, token, err := tirtcapi.PostTokenService(ctx, client, tirtcCfg.BaseURL, tirtcCfg.AccessID, tirtcCfg.AppID, tirtcCfg.SecretKey, voipReq)
	if err != nil {
		return err
	}

	remark, remarkErr := profiler.GetDeviceVoipContactRemark(ctx, deviceID, m.OpenID, wxAppID)
	if remarkErr != nil {
		slog.WarnContext(ctx, "voip notify contact remark lookup failed")
		remark = ""
	}
	push := map[string]any{
		"wx_app_id":        wxAppID,
		"wx_model_id":      modelID,
		"wx_room_id":       m.RoomID,
		"wx_room_type":     roomType,
		"wx_user_openid":   m.OpenID,
		"wx_user_remark":   remark,
		"wx_user_nickname": remark,
		"wx_server_token":  m.ServerToken,
		"wx_session_key":   m.SessionKey,
		"wx_payload":       m.Payload,
		"peer_id":          peerID,
		"token":            token,
	}
	if p := m.PayloadData; p != nil {
		push["wx_call_id"] = p.ID
		push["wx_from"] = p.From
	}
	if err := authorizeRoom(ctx, profiler, wxAppID, deviceID, m); err != nil {
		return roomRecheckError{err}
	}

	topic := "device/sn_" + deviceID + "/cmd"
	envelope := map[string]any{"type": "call_incoming", "channel": "wx", "payload": push}
	return publisher.PublishContext(ctx, topic, 1, envelope)
}

const localVoipPrefix = "/v1/voip"

// proxyNotification 将原始微信回调请求原样转发给 endpoint，保留 query string。
// endpoint 已由 ProxyEndpointFor 处理好路径前缀替换，直接拼 /notification/... 部分即可。
func proxyNotification(c *gin.Context, msg *voipMessage, endpoint string, body []byte) {
	reqURI := c.Request.URL.RequestURI()
	reqURI = strings.TrimPrefix(reqURI, localVoipPrefix)
	target := strings.TrimRight(endpoint, "/") + reqURI
	slog.DebugContext(c.Request.Context(), "voip notify proxy req", "body_bytes", len(body))
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		rejectNotification(c, msg, ErrCodeWxaPushToDeviceFailed, "创建 VoIP 回调代理请求失败", "proxy_notification", "build_request_failed")
		return
	}
	for k, vs := range c.Request.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := internaltirtcapi.DefaultHTTPClient().Do(req)
	if err != nil {
		rejectNotification(c, msg, ErrCodeWxaPushToDeviceFailed, "转发 VoIP 回调代理请求失败", "proxy_notification", "request_failed")
		return
	}
	defer resp.Body.Close()
	rb, err := io.ReadAll(resp.Body)
	if err != nil {
		rejectNotification(c, msg, ErrCodeWxaPushToDeviceFailed, "读取 VoIP 回调代理响应失败", "proxy_notification", "read_response_failed")
		return
	}
	slog.InfoContext(c.Request.Context(), "voip notify proxy done", "status", resp.StatusCode)
	c.Data(resp.StatusCode, resp.Header.Get("Content-Type"), rb)
}
