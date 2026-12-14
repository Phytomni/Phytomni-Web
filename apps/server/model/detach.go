package model

import (
	"context"

	"phytomni-server/utils"
)

// DetachContext returns a context for work that outlives the HTTP request. Call
// it before the handler returns: gin reuses a *gin.Context for the next request,
// so nothing that still points at one may be kept. Only the SQL audit actor and
// the request id are carried over, and the result is never canceled.
func DetachContext(ctx context.Context) context.Context {
	parent := context.Background()
	if id, ok := utils.RequestID(ctx); ok {
		parent = utils.WithRequestID(parent, id)
	}
	return detachedContext{
		Context:  parent,
		userID:   ctx.Value("user_id"),
		username: ctx.Value("username"),
	}
}

// detachedContext answers the two keys db.SqlLogger reads.
type detachedContext struct {
	context.Context
	userID   interface{}
	username interface{}
}

func (c detachedContext) Value(key interface{}) interface{} {
	switch key {
	case "user_id":
		return c.userID
	case "username":
		return c.username
	}
	return c.Context.Value(key)
}
