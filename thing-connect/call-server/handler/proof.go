package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"thing-connect/call-server/apiresp"
	"thing-connect/internal/call"
	"thing-connect/internal/deviceauth"
)

func (s *Server) SetConnectionProofs(proofs *call.ConnectionProofs) {
	s.connectionProofs = proofs
}

func (s *Server) claimConnectionProof(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var body struct {
		Grant      string `json:"call_grant"`
		Room       string `json:"room_id"`
		Connection string `json:"connection_id"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if c.ShouldBindJSON(&body) != nil {
		apiresp.Fail(c, apiresp.ErrBadParam, "请输入通话房间、连接和凭证")
		return
	}
	if s.connectionProofs == nil {
		apiresp.Fail(c, apiresp.ErrInternal, "通话连接校验未初始化")
		return
	}
	peer, err := s.connectionProofs.Claim(c.Request.Context(), body.Room, deviceauth.DeviceID(c), body.Connection, body.Grant)
	switch {
	case errors.Is(err, call.ErrProofInvalid):
		apiresp.Fail(c, apiresp.ErrBadParam, "通话连接凭证格式无效")
	case errors.Is(err, call.ErrForbidden):
		apiresp.Fail(c, apiresp.ErrForbidden, "该连接没有当前通话权限")
	case err != nil:
		apiresp.Fail(c, apiresp.ErrInternal, "通话连接校验暂不可用")
	default:
		apiresp.OK(c, gin.H{"room_id": body.Room, "peer_id": peer})
	}
}
