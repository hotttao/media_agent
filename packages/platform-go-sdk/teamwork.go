package platformsdk

import (
	"context"
	"errors"
	adapter "media_agent/packages/platform-go-sdk/biz/shared/client"
	flow "media_agent/packages/platform-go-sdk/biz/workflow/teamwork_access"
	"net/url"
	"strings"
)

// TeamworkConfig uses a personal platform API Token with api.access. The token
// provider supports rotation without global caches. Application credentials do
// not authorize platform project management. Never expose this client to a browser.
type TeamworkConfig struct {
	BaseURL string
	Token   func(context.Context) (string, error)
}
type TeamworkClient = flow.Flow

func NewTeamwork(c TeamworkConfig) (*TeamworkClient, error) {
	u, e := url.Parse(c.BaseURL)
	if e != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || c.Token == nil {
		return nil, errors.New("invalid Teamwork configuration")
	}
	api, e := adapter.New(strings.TrimRight(u.String(), "/"))
	if e != nil {
		return nil, e
	}
	return flow.New(api, c.Token), nil
}
