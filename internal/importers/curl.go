// Package importers converts cURL commands, Postman collections/environments
// and JetBrains HTTP Client files into ReqBox documents.
package importers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/matrachma/reqbox/internal/model"
)

// tokenize splits a shell command line into words, handling single quotes,
// double quotes, $'ANSI-C' quotes, backslash escapes and line continuations
// (both "\" and Windows cmd "^").
func tokenize(s string) ([]string, error) {
	var (
		words   []string
		cur     strings.Builder
		inWord  bool
		i       int
		runes   = []rune(s)
		n       = len(runes)
		flush   = func() { words = append(words, cur.String()); cur.Reset(); inWord = false }
		isSpace = func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }
	)
	for i < n {
		c := runes[i]
		switch {
		case c == '\\' && i+1 < n && (runes[i+1] == '\n' || (runes[i+1] == '\r' && i+2 < n && runes[i+2] == '\n')):
			// line continuation
			i += 2
			if runes[i-1] == '\r' {
				i++
			}
		case c == '^' && i+1 < n && (runes[i+1] == '\n' || runes[i+1] == '\r') && !inWord:
			i++
		case isSpace(c):
			if inWord {
				flush()
			}
			i++
		case c == '\'':
			inWord = true
			i++
			for i < n && runes[i] != '\'' {
				cur.WriteRune(runes[i])
				i++
			}
			if i >= n {
				return nil, errors.New("unterminated single quote")
			}
			i++
		case c == '$' && i+1 < n && runes[i+1] == '\'':
			inWord = true
			i += 2
			for i < n && runes[i] != '\'' {
				if runes[i] == '\\' && i+1 < n {
					i++
					switch runes[i] {
					case 'n':
						cur.WriteRune('\n')
					case 't':
						cur.WriteRune('\t')
					case 'r':
						cur.WriteRune('\r')
					case '0':
						cur.WriteRune(0)
					default:
						cur.WriteRune(runes[i])
					}
					i++
					continue
				}
				cur.WriteRune(runes[i])
				i++
			}
			if i >= n {
				return nil, errors.New("unterminated $' quote")
			}
			i++
		case c == '"':
			inWord = true
			i++
			for i < n && runes[i] != '"' {
				if runes[i] == '\\' && i+1 < n && strings.ContainsRune("\"\\$`\n", runes[i+1]) {
					if runes[i+1] != '\n' {
						cur.WriteRune(runes[i+1])
					}
					i += 2
					continue
				}
				cur.WriteRune(runes[i])
				i++
			}
			if i >= n {
				return nil, errors.New("unterminated double quote")
			}
			i++
		case c == '\\' && i+1 < n:
			inWord = true
			cur.WriteRune(runes[i+1])
			i += 2
		default:
			inWord = true
			cur.WriteRune(c)
			i++
		}
	}
	if inWord {
		flush()
	}
	return words, nil
}

// flags that take a value
var curlValueFlags = map[string]string{
	"-X": "request", "--request": "request",
	"-H": "header", "--header": "header",
	"-d": "data", "--data": "data", "--data-ascii": "data", "--data-binary": "data-binary", "--data-raw": "data-raw",
	"--data-urlencode": "data-urlencode", "--json": "json",
	"-F": "form", "--form": "form", "--form-string": "form-string",
	"-u": "user", "--user": "user",
	"-A": "user-agent", "--user-agent": "user-agent",
	"-e": "referer", "--referer": "referer",
	"-b": "cookie", "--cookie": "cookie",
	"--url": "url",
	"-m":    "max-time", "--max-time": "max-time",
	"-x":    "proxy", "--proxy": "proxy",
	"--oauth2-bearer": "bearer",
	// accepted but ignored
	"-o": "", "--output": "", "--connect-timeout": "", "-U": "", "--proxy-user": "", "-w": "", "--write-out": "",
	"--retry": "", "-c": "", "--cookie-jar": "", "--cacert": "", "--cert": "", "--key": "", "-r": "", "--range": "",
	"--resolve": "", "--limit-rate": "", "-T": "", "--upload-file": "", "-E": "", "--max-redirs": "",
}

// boolean flags we act on; any other unknown flag is ignored
var curlBoolFlags = map[string]string{
	"-G": "get", "--get": "get",
	"-k": "insecure", "--insecure": "insecure",
	"-L": "location", "--location": "location",
	"-I": "head", "--head": "head",
	"--compressed": "compressed",
}

var jsonLike = regexp.MustCompile(`^\s*[\[{]`)

// stripLeadingShellComments strips leading blank lines and shell comment lines
// (lines whose trimmed content is empty or starts with "#") before tokenizing
// a cURL command, leaving "#" inside arguments, URLs, or bodies untouched.
func stripLeadingShellComments(cmd string) string {
	i := 0
	for i < len(cmd) {
		end := strings.IndexAny(cmd[i:], "\r\n")
		var line string
		var next int
		if end < 0 {
			line = cmd[i:]
			next = len(cmd)
		} else {
			line = cmd[i : i+end]
			next = i + end + 1
			if cmd[i+end] == '\r' && next < len(cmd) && cmd[next] == '\n' {
				next++
			}
		}
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			return cmd[i:]
		}
		i = next
	}
	return ""
}

// ParseCurl parses a cURL command into a request spec.
func ParseCurl(cmd string) (model.RequestSpec, error) {
	spec, _, err := ParseCurlWithProxy(cmd)
	return spec, err
}

// ParseCurlWithProxy parses a cURL command into a request spec and returns
// any -x / --proxy URL found in the command.
func ParseCurlWithProxy(cmd string) (model.RequestSpec, string, error) {
	spec := model.NewRequestSpec()
	cleaned := stripLeadingShellComments(strings.TrimPrefix(cmd, "\uFEFF"))
	words, err := tokenize(strings.TrimSpace(cleaned))
	if err != nil {
		return spec, "", err
	}
	if len(words) == 0 {
		return spec, "", errors.New("empty command")
	}
	if words[0] == "curl" || strings.HasSuffix(words[0], "/curl") || words[0] == "curl.exe" {
		words = words[1:]
	} else if !strings.HasPrefix(words[0], "-") && !strings.Contains(words[0], ".") && !strings.Contains(words[0], ":") {
		return spec, "", errors.New("not a curl command")
	}

	var (
		method                  string
		rawURL                  string
		proxyURL                string
		dataParts               []string
		formFields              []model.MultipartField
		getMode, head, jsonFlag bool
		dataIsForm              = true
	)
	spec.Options.FollowRedirects = false

	addHeader := func(h string) {
		k, v, ok := strings.Cut(h, ":")
		if !ok {
			// "-H 'X-Empty;'" sends an empty header in curl
			if strings.HasSuffix(h, ";") {
				spec.Headers = append(spec.Headers, model.KV{Key: strings.TrimSuffix(h, ";"), Enabled: true})
			}
			return
		}
		spec.Headers = append(spec.Headers, model.KV{Key: strings.TrimSpace(k), Value: strings.TrimSpace(v), Enabled: true})
	}

	handle := func(name, val string) {
		switch name {
		case "request":
			method = strings.ToUpper(val)
		case "header":
			addHeader(val)
		case "data", "data-binary", "data-raw":
			if name != "data-raw" && strings.HasPrefix(val, "@") {
				dataIsForm = false
				dataParts = append(dataParts, "<file "+val[1:]+">")
				return
			}
			if name == "data" || name == "data-binary" {
				if name == "data" {
					val = strings.NewReplacer("\r", "", "\n", "").Replace(val)
				}
			}
			dataParts = append(dataParts, val)
		case "data-urlencode":
			if k, v, ok := strings.Cut(val, "="); ok {
				dataParts = append(dataParts, k+"="+url.QueryEscape(v))
			} else {
				dataParts = append(dataParts, url.QueryEscape(strings.TrimPrefix(val, "=")))
			}
		case "json":
			jsonFlag = true
			dataParts = append(dataParts, val)
		case "form", "form-string":
			k, v, _ := strings.Cut(val, "=")
			f := model.MultipartField{Key: k, Value: v, Type: "text", Enabled: true}
			if name == "form" && strings.HasPrefix(v, "@") {
				parts := strings.Split(v[1:], ";")
				f.Type = "file"
				f.Value = ""
				f.FileName = path.Base(parts[0])
				for _, p := range parts[1:] {
					if ct, ok := strings.CutPrefix(p, "type="); ok {
						f.ContentType = ct
					} else if fn, ok := strings.CutPrefix(p, "filename="); ok {
						f.FileName = fn
					}
				}
			} else if name == "form" && strings.HasPrefix(v, "<") {
				f.Value = "<file " + v[1:] + ">"
			}
			formFields = append(formFields, f)
		case "user":
			u, p, _ := strings.Cut(val, ":")
			spec.Auth = model.Auth{Type: model.AuthBasic, Username: u, Password: p}
		case "bearer":
			spec.Auth = model.Auth{Type: model.AuthBearer, Token: val}
		case "user-agent":
			spec.Headers = append(spec.Headers, model.KV{Key: "User-Agent", Value: val, Enabled: true})
		case "referer":
			spec.Headers = append(spec.Headers, model.KV{Key: "Referer", Value: val, Enabled: true})
		case "cookie":
			if strings.Contains(val, "=") {
				spec.Headers = append(spec.Headers, model.KV{Key: "Cookie", Value: val, Enabled: true})
			}
		case "url":
			rawURL = val
		case "max-time":
			if f, err := strconv.ParseFloat(val, 64); err == nil && f > 0 {
				spec.Options.TimeoutMs = int(f * 1000)
			}
		case "proxy":
			proxyURL = strings.TrimSpace(val)
		case "get":
			getMode = true
		case "insecure":
			spec.Options.VerifySSL = false
		case "location":
			spec.Options.FollowRedirects = true
		case "head":
			head = true
		}
	}

	for i := 0; i < len(words); i++ {
		w := words[i]
		if w == "" {
			continue
		}
		if !strings.HasPrefix(w, "-") || w == "-" {
			if rawURL == "" {
				rawURL = w
			}
			continue
		}
		if strings.HasPrefix(w, "--") {
			name, inline, hasInline := strings.Cut(w, "=")
			if kind, ok := curlValueFlags[name]; ok {
				val := inline
				if !hasInline {
					if i+1 >= len(words) {
						return spec, "", fmt.Errorf("flag %s needs a value", name)
					}
					i++
					val = words[i]
				}
				handle(kind, val)
			} else if kind, ok := curlBoolFlags[name]; ok {
				handle(kind, "")
			}
			continue
		}
		// short flags, possibly combined (-sSL) or with attached value (-XPOST)
		for j := 1; j < len(w); j++ {
			f := "-" + string(w[j])
			if kind, ok := curlValueFlags[f]; ok {
				val := w[j+1:]
				if val == "" {
					if i+1 >= len(words) {
						return spec, "", fmt.Errorf("flag %s needs a value", f)
					}
					i++
					val = words[i]
				}
				handle(kind, val)
				break
			}
			if kind, ok := curlBoolFlags[f]; ok {
				handle(kind, "")
			}
		}
	}

	if rawURL == "" {
		return spec, "", errors.New("no URL found in curl command")
	}
	spec.URL = rawURL

	data := strings.Join(dataParts, "&")
	switch {
	case head:
		spec.Method = "HEAD"
	case method != "":
		spec.Method = method
	case getMode:
		spec.Method = "GET"
	case len(dataParts) > 0 || len(formFields) > 0:
		spec.Method = "POST"
	default:
		spec.Method = "GET"
	}

	if getMode && len(dataParts) > 0 {
		sep := "?"
		if strings.Contains(spec.URL, "?") {
			sep = "&"
		}
		spec.URL += sep + data
	} else if len(formFields) > 0 {
		spec.Body = model.Body{Mode: model.BodyMultipart, Multipart: formFields}
		spec.Headers = removeHeader(spec.Headers, "Content-Type", "multipart/")
	} else if len(dataParts) > 0 {
		ct, _ := spec.HeaderValue("Content-Type")
		ctl := strings.ToLower(ct)
		switch {
		case jsonFlag:
			spec.Body = model.Body{Mode: model.BodyJSON, Raw: data}
			if ct == "" {
				spec.Headers = append(spec.Headers, model.KV{Key: "Accept", Value: "application/json", Enabled: true})
			}
			spec.Headers = removeHeader(spec.Headers, "Content-Type", "application/json")
		case strings.Contains(ctl, "json") || (ct == "" && jsonLike.MatchString(data) && json.Valid([]byte(data))):
			spec.Body = model.Body{Mode: model.BodyJSON, Raw: data}
			spec.Headers = removeHeader(spec.Headers, "Content-Type", "application/json")
		case dataIsForm && (strings.Contains(ctl, "x-www-form-urlencoded") || ct == "") && looksLikeForm(data):
			spec.Body = model.Body{Mode: model.BodyForm, Form: parseFormPairs(data)}
			spec.Headers = removeHeader(spec.Headers, "Content-Type", "application/x-www-form-urlencoded")
		default:
			if ct == "" {
				ct = "application/x-www-form-urlencoded"
			}
			spec.Body = model.Body{Mode: model.BodyRaw, Raw: data, ContentType: ct}
			spec.Headers = removeHeader(spec.Headers, "Content-Type", "")
		}
	}
	// Turn "Authorization: Bearer x" into bearer auth for a nicer UI.
	if spec.Auth.Type == model.AuthNone {
		for i, h := range spec.Headers {
			if strings.EqualFold(h.Key, "Authorization") {
				if tok, ok := cutPrefixFold(h.Value, "Bearer "); ok {
					spec.Auth = model.Auth{Type: model.AuthBearer, Token: strings.TrimSpace(tok)}
					spec.Headers = append(spec.Headers[:i:i], spec.Headers[i+1:]...)
				}
				break
			}
		}
	}
	return spec, proxyURL, nil
}

func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return s, false
}

// removeHeader drops headers named name whose value starts with valuePrefix
// (case-insensitive; empty prefix matches all).
func removeHeader(hs []model.KV, name, valuePrefix string) []model.KV {
	out := hs[:0:0]
	for _, h := range hs {
		if strings.EqualFold(h.Key, name) && strings.HasPrefix(strings.ToLower(h.Value), valuePrefix) {
			continue
		}
		out = append(out, h)
	}
	return out
}

var formPairRe = regexp.MustCompile(`^[^=&\s]+(=[^&]*)?(&[^=&\s]+(=[^&]*)?)*$`)

func looksLikeForm(s string) bool {
	return formPairRe.MatchString(s)
}

func parseFormPairs(s string) []model.KV {
	out := []model.KV{}
	for _, part := range strings.Split(s, "&") {
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		if dk, err := url.QueryUnescape(k); err == nil {
			k = dk
		}
		if dv, err := url.QueryUnescape(v); err == nil {
			v = dv
		}
		out = append(out, model.KV{Key: k, Value: v, Enabled: true})
	}
	return out
}
