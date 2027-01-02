package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/ai"
	"thing-connect/internal/apiresp"
	"thing-connect/internal/deviceauth"
)

type Server struct {
	jwtSecret string
	tokens    *ai.Tokens
}

func NewServer(jwtSecret string, tokens *ai.Tokens) *Server {
	return &Server{jwtSecret: jwtSecret, tokens: tokens}
}

func (s *Server) Register(r *gin.Engine) {
	v1 := r.Group("/v1")
	v1.GET("/ai/token", s.getAIToken)
}

func (s *Server) getAIToken(c *gin.Context) {
	deviceID, err := deviceauth.FormalFromRequest(c, s.jwtSecret)
	if err != nil {
		apiresp.Unauthorized(c)
		return
	}
	token, err := s.tokens.Issue(c.Request.Context(), deviceID)
	var limited *ai.TokenRateLimit
	var rejected *ai.TokenRejected
	switch {
	case err == nil:
		apiresp.OK(c, token)
	case errors.Is(err, ai.ErrTokenUnbound):
		apiresp.Fail(c, http.StatusGone, apiresp.CodeDevReset, ai.ErrTokenUnbound.Error())
	case errors.As(err, &limited):
		c.Header("Retry-After", strconv.FormatInt(limited.RetryAfter, 10))
		apiresp.Fail(c, http.StatusTooManyRequests, apiresp.CodeRateLimit, limited.Error())
	case errors.As(err, &rejected):
		apiresp.Fail(c, http.StatusOK, int(rejected.Code), rejected.Error())
	case errors.Is(err, ai.ErrTokenFetch), c.Request.Context().Err() != nil:
		apiresp.Fail(c, http.StatusOK, -1, ai.ErrTokenFetch.Error())
	default:
		apiresp.Internal(c, "AI device binding lookup failed")
	}
}
