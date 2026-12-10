package importers

import (
	"encoding/json"
	"strings"
)

// Import kinds.
const (
	KindCurl        = "curl"
	KindPostman     = "postman"
	KindPostmanEnv  = "postman_env"
	KindHTTPFile    = "http"
	KindReqBox      = "reqbox"
	KindUnknownJSON = "unknown_json"
	KindUnknown     = "unknown"
)

// Detect guesses the format of an import payload.
func Detect(content string) string {
	t := strings.TrimSpace(strings.TrimPrefix(content, "\uFEFF"))
	if t == "" {
		return KindUnknown
	}
	if strings.HasPrefix(t, "{") {
		var probe struct {
			Format string          `json:"format"`
			Info   json.RawMessage `json:"info"`
			Item   json.RawMessage `json:"item"`
			Values json.RawMessage `json:"values"`
		}
		if err := json.Unmarshal([]byte(t), &probe); err != nil {
			return KindUnknown
		}
		switch {
		case probe.Format == "reqbox-backup":
			return KindReqBox
		case probe.Info != nil || probe.Item != nil:
			return KindPostman
		case probe.Values != nil:
			return KindPostmanEnv
		}
		return KindUnknownJSON
	}
	t = strings.TrimSpace(stripLeadingShellComments(t))
	if t != "" {
		first := strings.Fields(t)[0]
		if first == "curl" || strings.HasSuffix(first, "/curl") || first == "curl.exe" {
			return KindCurl
		}
	}
	return KindHTTPFile
}
