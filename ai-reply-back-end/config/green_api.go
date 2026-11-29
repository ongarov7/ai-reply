package config

import (
	"net/url"
	"regexp"
)

type GreenAPI struct {
	URL        string
	InstanceID string
	Token      string
}

var greenAPITokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func (g GreenAPI) validate() []string {
	var problems []string
	base, err := url.Parse(g.URL)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil ||
		base.RawPath != "" || (base.Path != "" && base.Path != "/") || base.RawQuery != "" || base.ForceQuery ||
		base.Fragment != "" {
		problems = append(problems, "GREEN_API_URL must be the HTTPS API origin shown by GREEN-API")
	}
	if g.InstanceID == "" || !isDigits(g.InstanceID, len(g.InstanceID)) {
		problems = append(problems, "GREEN_API_INSTANCE_ID must be a numeric instance ID")
	}
	if !greenAPITokenPattern.MatchString(g.Token) {
		problems = append(problems, "GREEN_API_TOKEN must be set to the instance API token")
	}
	return problems
}
