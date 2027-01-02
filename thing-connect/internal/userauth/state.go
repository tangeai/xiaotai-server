package userauth

import (
	"context"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/bearer"
)

type StateChecker interface {
	UserAuthState(context.Context, int64) (status int8, revision int64, err error)
}

type Revocations interface {
	Revoked(ctx context.Context, userID, issuedAt int64) (bool, error)
}

func validState(ctx context.Context, db StateChecker, claims Claims) bool {
	status, revision, err := db.UserAuthState(ctx, claims.UserID)
	return err == nil && status == 1 && revision == claims.AuthRevision
}

// EnforceState checks only user credentials. Device and public routes retain
// their own authentication and error handling.
func EnforceState(db StateChecker, secret string) gin.HandlerFunc {
	if db == nil {
		panic("userauth requires account state")
	}
	return func(c *gin.Context) {
		values := bearer.Request(c, secret)
		_, device := values["device_id"]
		if _, user := values["user_id"]; device || !user {
			c.Next()
			return
		}
		claims, err := identity(values)
		if err != nil || !validState(c.Request.Context(), db, claims) {
			unauthorized(c)
			return
		}
		c.Next()
	}
}

// Session authenticates user-server requests before recording activity.
func Session(secret string, db StateChecker, revocations Revocations, active func(int64)) gin.HandlerFunc {
	if db == nil || revocations == nil {
		panic("userauth requires account state and revocations")
	}
	return func(c *gin.Context) {
		claims, err := FromRequest(c, secret)
		ctx := c.Request.Context()
		if err != nil || !validState(ctx, db, claims) {
			unauthorized(c)
			return
		}
		revoked, err := revocations.Revoked(ctx, claims.UserID, claims.IssuedAt)
		if err != nil || revoked {
			unauthorized(c)
			return
		}
		if active != nil {
			active(claims.UserID)
		}
		c.Set("user_id", claims.UserID)
		c.Next()
	}
}
