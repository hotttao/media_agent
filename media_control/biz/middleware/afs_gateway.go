package middleware

import (
	"context"
	"crypto/subtle"
	"github.com/cloudwego/hertz/pkg/app"
)

var afsGatewayCredential string

func ConfigureAFSGateway(credential string) { afsGatewayCredential = credential }
func AFSGateway() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		provided := string(c.GetHeader("X-AFS-Gateway-Credential"))
		if afsGatewayCredential == "" || provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(afsGatewayCredential)) != 1 {
			c.JSON(403, map[string]string{"error": "afs_gateway_identity_required"})
			c.Abort()
			return
		}
		c.Next(ctx)
	}
}
