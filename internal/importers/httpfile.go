package importers

import (
	"errors"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/matrachma/reqbox/internal/model"
)

var (
	httpMethods   = "GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|TRACE|CONNECT"
	requestLineRe = regexp.MustCompile(`^(?i)(` + httpMethods + `)\s+(\S.*?)(?:\s+HTTP/[0-9.]+)?\s*$`)
	bareURLRe     = regexp.MustCompile(`^(https?://|\{\{|/|localhost)\S*(?:\s+HTTP/[0-9.]+)?\s*$`)
	fileVarRe     = regexp.MustCompile(`^@([A-Za-z_][\w.-]*)\s*=\s*(.*)$`)
	directiveRe   = regexp.MustCompile(`^(?:#|//)\s*@([\w-]+)\s*(.*)$`)
	headerRe      = regexp.MustCompile(`^([!#$%&'*+.^_` + "`" + `|~0-9A-Za-z-]+)\s*:\s?(.*)$`)
)

func isComment(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "#") || strings.HasPrefix(t, "//")
}

// ParseHTTPFile parses a JetBrains HTTP Client (.http / .rest) file. Inline
// file variables ("@name = value") are returned as an environment.
func ParseHTTPFile(fileName, content string) (model.CollectionDoc, *model.EnvironmentDoc, error) {
	content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	content = strings.TrimPrefix(content, "\uFEFF")
	lines := strings.Split(content, "\n")

	name := strings.TrimSuffix(strings.TrimSuffix(path.Base(fileName), ".http"), ".rest")
	if name == "" || name == "." || name == "/" {
		name = "HTTP file"
	}
	doc := model.CollectionDoc{Name: name}
	var vars []model.Variable

	// split into blocks on ### separators
	type block struct {
		title string
		lines []string
	}
	blocks := []block{{}}
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "###") {
			blocks = append(blocks, block{title: strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#"))})
			continue
		}
		blocks[len(blocks)-1].lines = append(blocks[len(blocks)-1].lines, l)
	}

	for _, b := range blocks {
		req, ok, blockVars := parseHTTPBlock(b.title, b.lines)
		vars = append(vars, blockVars...)
		if ok {
			doc.Requests = append(doc.Requests, req)
		}
	}
	if len(doc.Requests) == 0 {
		return doc, nil, errors.New("no requests found in .http file")
	}
	var env *model.EnvironmentDoc
	if len(vars) > 0 {
		env = &model.EnvironmentDoc{Name: name + " (file variables)", Variables: vars}
	}
	return doc, env, nil
}

func parseHTTPBlock(title string, lines []string) (model.RequestDoc, bool, []model.Variable) {
	var vars []model.Variable
	spec := model.NewRequestSpec()
	name := title
	i := 0

	// preamble: comments, directives, variables, blank lines
	for ; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			continue
		}
		if m := directiveRe.FindStringSubmatch(t); m != nil {
			switch strings.ToLower(m[1]) {
			case "name":
				if v := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(m[2]), "=")); v != "" {
					name = v
				}
			case "no-redirect":
				spec.Options.FollowRedirects = false
			case "timeout":
				if n, err := strconv.Atoi(strings.Fields(m[2] + " 0")[0]); err == nil && n > 0 {
					spec.Options.TimeoutMs = n * 1000
				}
			}
			continue
		}
		if isComment(t) {
			continue
		}
		if m := fileVarRe.FindStringSubmatch(t); m != nil {
			vars = append(vars, model.Variable{Key: m[1], Value: strings.TrimSpace(m[2]), Enabled: true})
			continue
		}
		break
	}
	if i >= len(lines) {
		return model.RequestDoc{}, false, vars
	}

	// request line
	t := strings.TrimSpace(lines[i])
	if m := requestLineRe.FindStringSubmatch(t); m != nil {
		spec.Method = strings.ToUpper(m[1])
		spec.URL = strings.TrimSpace(m[2])
	} else if bareURLRe.MatchString(t) {
		spec.Method = "GET"
		spec.URL = strings.Fields(t)[0]
	} else {
		return model.RequestDoc{}, false, vars
	}
	i++
	// multi-line URL continuation (indented ?query / &param / /path lines)
	for ; i < len(lines); i++ {
		l := lines[i]
		if len(l) == 0 || (l[0] != ' ' && l[0] != '\t') {
			break
		}
		c := strings.TrimSpace(l)
		if c == "" || !strings.ContainsAny(c[:1], "?&/") {
			break
		}
		spec.URL += c
	}

	// headers until blank line
	for ; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			i++
			break
		}
		if isComment(l) {
			continue
		}
		if m := headerRe.FindStringSubmatch(l); m != nil {
			spec.Headers = append(spec.Headers, model.KV{Key: m[1], Value: strings.TrimSpace(m[2]), Enabled: true})
			continue
		}
		// a body without the blank separator line: treat the rest as body
		break
	}

	// body (minus response handler / redirect lines)
	var body []string
	inHandler := false
	for ; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		if inHandler {
			if strings.Contains(t, "%}") {
				inHandler = false
			}
			continue
		}
		if strings.HasPrefix(t, "> {%") {
			if !strings.Contains(t, "%}") {
				inHandler = true
			}
			continue
		}
		if strings.HasPrefix(t, "> ") || strings.HasPrefix(t, ">> ") || strings.HasPrefix(t, ">>! ") || strings.HasPrefix(t, "<> ") {
			continue
		}
		body = append(body, l)
	}
	for len(body) > 0 && strings.TrimSpace(body[len(body)-1]) == "" {
		body = body[:len(body)-1]
	}
	raw := strings.Join(body, "\n")
	applyHTTPBody(&spec, raw)
	applyAuthHeader(&spec)

	if name == "" {
		name = spec.Method + " " + spec.URL
	}
	return model.RequestDoc{Name: name, Spec: spec}, true, vars
}

func applyHTTPBody(spec *model.RequestSpec, raw string) {
	if strings.TrimSpace(raw) == "" {
		return
	}
	ct, _ := spec.HeaderValue("Content-Type")
	ctl := strings.ToLower(ct)
	switch {
	case strings.Contains(ctl, "json") || (ct == "" && jsonLike.MatchString(raw)):
		spec.Body = model.Body{Mode: model.BodyJSON, Raw: raw}
		spec.Headers = removeHeader(spec.Headers, "Content-Type", "application/json")
	case strings.Contains(ctl, "x-www-form-urlencoded"):
		joined := strings.ReplaceAll(raw, "\n", "")
		spec.Body = model.Body{Mode: model.BodyForm, Form: parseFormPairs(joined)}
		spec.Headers = removeHeader(spec.Headers, "Content-Type", "")
	case strings.HasPrefix(ctl, "multipart/form-data"):
		if fields, ok := parseMultipartText(ct, raw); ok {
			spec.Body = model.Body{Mode: model.BodyMultipart, Multipart: fields}
			spec.Headers = removeHeader(spec.Headers, "Content-Type", "")
			return
		}
		spec.Body = model.Body{Mode: model.BodyRaw, Raw: raw, ContentType: ct}
		spec.Headers = removeHeader(spec.Headers, "Content-Type", "")
	default:
		spec.Body = model.Body{Mode: model.BodyRaw, Raw: raw, ContentType: ct}
		spec.Headers = removeHeader(spec.Headers, "Content-Type", "")
	}
}

var (
	boundaryRe = regexp.MustCompile(`boundary="?([^";]+)"?`)
	dispNameRe = regexp.MustCompile(`\bname="([^"]*)"`)
	dispFileRe = regexp.MustCompile(`\bfilename="([^"]*)"`)
)

func parseMultipartText(ct, raw string) ([]model.MultipartField, bool) {
	m := boundaryRe.FindStringSubmatch(ct)
	if m == nil {
		return nil, false
	}
	delim := "--" + m[1]
	var fields []model.MultipartField
	for _, part := range strings.Split(raw, delim) {
		part = strings.TrimPrefix(part, "\n")
		if strings.TrimSpace(part) == "" || strings.HasPrefix(part, "--") {
			continue
		}
		headers, content, _ := strings.Cut(part, "\n\n")
		content = strings.TrimSuffix(content, "\n")
		f := model.MultipartField{Type: "text", Enabled: true}
		for _, h := range strings.Split(headers, "\n") {
			k, v, _ := strings.Cut(h, ":")
			switch strings.ToLower(strings.TrimSpace(k)) {
			case "content-disposition":
				if n := dispNameRe.FindStringSubmatch(v); n != nil {
					f.Key = n[1]
				}
				if fn := dispFileRe.FindStringSubmatch(v); fn != nil {
					f.Type = "file"
					f.FileName = fn[1]
				}
			case "content-type":
				f.ContentType = strings.TrimSpace(v)
			}
		}
		if f.Key == "" {
			return nil, false
		}
		if ref, ok := strings.CutPrefix(strings.TrimSpace(content), "< "); ok {
			f.Type = "file"
			if f.FileName == "" {
				f.FileName = path.Base(strings.TrimSpace(ref))
			}
			content = ""
		}
		if f.Type == "file" {
			f.Value = ""
		} else {
			f.Value = content
		}
		fields = append(fields, f)
	}
	return fields, len(fields) > 0
}

// applyAuthHeader turns Bearer / JetBrains-style "Basic user pass" headers
// into structured auth.
func applyAuthHeader(spec *model.RequestSpec) {
	for i, h := range spec.Headers {
		if !strings.EqualFold(h.Key, "Authorization") {
			continue
		}
		if tok, ok := cutPrefixFold(h.Value, "Bearer "); ok {
			spec.Auth = model.Auth{Type: model.AuthBearer, Token: strings.TrimSpace(tok)}
		} else if cred, ok := cutPrefixFold(h.Value, "Basic "); ok {
			parts := strings.Fields(cred)
			switch {
			case len(parts) == 2:
				spec.Auth = model.Auth{Type: model.AuthBasic, Username: parts[0], Password: parts[1]}
			case len(parts) == 1 && strings.Contains(parts[0], ":"):
				u, p, _ := strings.Cut(parts[0], ":")
				spec.Auth = model.Auth{Type: model.AuthBasic, Username: u, Password: p}
			default:
				return
			}
		} else {
			return
		}
		spec.Headers = append(spec.Headers[:i:i], spec.Headers[i+1:]...)
		return
	}
}
