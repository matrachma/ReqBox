// Package exporters renders request specs as code snippets: cURL, JetBrains
// .http, Python requests and JavaScript fetch.
package exporters

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/matrachma/reqbox/internal/model"
)

// Formats lists supported export formats.
var Formats = []string{"curl", "http", "python", "fetch"}

// Proxy describes an effective proxy for cURL export.
type Proxy struct {
	URL      string
	Username string
	Password string
}

// ExportOptions customizes code export rendering.
type ExportOptions struct {
	Proxy *Proxy
}

// Export renders spec in the given format.
func Export(format string, name string, spec model.RequestSpec) (string, error) {
	return ExportWithOptions(format, name, spec, ExportOptions{})
}

// ExportWithOptions renders spec in the given format with optional settings.
func ExportWithOptions(format string, name string, spec model.RequestSpec, opts ExportOptions) (string, error) {
	spec.Normalize()
	switch strings.ToLower(format) {
	case "curl":
		return CurlWithProxy(spec, opts.Proxy), nil
	case "http", "jetbrains":
		return HTTPFile(name, spec), nil
	case "python", "requests":
		return Python(spec), nil
	case "fetch", "js", "javascript":
		return Fetch(spec), nil
	}
	return "", fmt.Errorf("unknown export format %q", format)
}

var varRe = regexp.MustCompile(`\{\{[^{}]*\}\}`)

// escapeKeepVars applies esc to s except inside {{variable}} references.
func escapeKeepVars(s string, esc func(string) string) string {
	var b strings.Builder
	last := 0
	for _, m := range varRe.FindAllStringIndex(s, -1) {
		b.WriteString(esc(s[last:m[0]]))
		b.WriteString(s[m[0]:m[1]])
		last = m[1]
	}
	b.WriteString(esc(s[last:]))
	return b.String()
}

func formEscape(s string) string { return escapeKeepVars(s, url.QueryEscape) }

// exportURL returns the URL with API-key-in-query auth applied.
func exportURL(spec model.RequestSpec) string {
	u := strings.TrimSpace(spec.URL)
	if spec.Auth.Type == model.AuthAPIKey && spec.Auth.In == "query" && spec.Auth.Key != "" {
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		u += sep + formEscape(spec.Auth.Key) + "=" + formEscape(spec.Auth.Value)
	}
	return u
}

const snapExportComment = "SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s."

var snapOffsetRe = regexp.MustCompile(`^[+-](?:[01]\d|2[0-3]):[0-5]\d$`)

func snapPlaceholderHeaders(auth model.Auth) []header {
	offset := strings.TrimSpace(auth.TimestampOffset)
	if !snapOffsetRe.MatchString(offset) {
		offset = model.DefaultSNAPTimestampOffset
	}
	tsPlaceholder := "<YYYY-MM-DDTHH:mm:ss" + offset + ">"
	if strings.EqualFold(strings.TrimSpace(auth.Mode), model.SNAPModeAsymmetric) {
		return []header{
			{key: "X-TIMESTAMP", value: tsPlaceholder},
			{key: "X-CLIENT-KEY", value: "<client-id>"},
			{key: "X-SIGNATURE", value: "<snap-signature>"},
		}
	}
	return []header{
		{key: "X-TIMESTAMP", value: tsPlaceholder},
		{key: "Authorization", value: "Bearer <access-token>"},
		{key: "X-SIGNATURE", value: "<snap-signature>"},
	}
}

func stripOverriddenHeaders(hs []header, overrides []header) []header {
	out := make([]header, 0, len(hs))
	for _, h := range hs {
		overridden := false
		for _, ov := range overrides {
			if strings.EqualFold(h.key, ov.key) {
				overridden = true
				break
			}
		}
		if !overridden {
			out = append(out, h)
		}
	}
	return out
}

type header struct{ key, value string }

// exportHeaders returns enabled headers plus auth (except basic, which each
// exporter renders natively) and a Content-Type for json/raw bodies.
func exportHeaders(spec model.RequestSpec, includeContentType bool) []header {
	var hs []header
	for _, h := range spec.Headers {
		if h.Enabled && strings.TrimSpace(h.Key) != "" {
			hs = append(hs, header{strings.TrimSpace(h.Key), h.Value})
		}
	}
	has := func(name string) bool {
		for _, h := range hs {
			if strings.EqualFold(h.key, name) {
				return true
			}
		}
		return false
	}
	switch spec.Auth.Type {
	case model.AuthBearer:
		if spec.Auth.Token != "" {
			hs = append(hs, header{"Authorization", "Bearer " + spec.Auth.Token})
		}
	case model.AuthAPIKey:
		if spec.Auth.In != "query" && spec.Auth.Key != "" {
			hs = append(hs, header{spec.Auth.Key, spec.Auth.Value})
		}
	case model.AuthSNAP:
		snapHeaders := snapPlaceholderHeaders(spec.Auth)
		hs = stripOverriddenHeaders(hs, snapHeaders)
		hs = append(hs, snapHeaders...)
	}
	if includeContentType && !has("Content-Type") {
		switch spec.Body.Mode {
		case model.BodyJSON:
			hs = append(hs, header{"Content-Type", "application/json"})
		case model.BodyRaw:
			ct := spec.Body.ContentType
			if ct == "" {
				ct = "text/plain"
			}
			hs = append(hs, header{"Content-Type", ct})
		}
	}
	return hs
}

func enabledForm(spec model.RequestSpec) []model.KV {
	var out []model.KV
	for _, kv := range spec.Body.Form {
		if kv.Enabled && kv.Key != "" {
			out = append(out, kv)
		}
	}
	return out
}

func enabledParts(spec model.RequestSpec) []model.MultipartField {
	var out []model.MultipartField
	for _, f := range spec.Body.Multipart {
		if f.Enabled && f.Key != "" {
			out = append(out, f)
		}
	}
	return out
}

func hasBody(spec model.RequestSpec) bool {
	switch spec.Body.Mode {
	case model.BodyJSON, model.BodyRaw:
		return spec.Body.Raw != ""
	case model.BodyForm:
		return len(enabledForm(spec)) > 0
	case model.BodyMultipart:
		return len(enabledParts(spec)) > 0
	}
	return false
}

func fileName(f model.MultipartField) string {
	if f.FileName != "" {
		return f.FileName
	}
	return "file"
}

// --- cURL ---

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Curl renders a cURL command.
func Curl(spec model.RequestSpec) string {
	return CurlWithProxy(spec, nil)
}

// CurlWithProxy renders a cURL command, emitting -x (and -U when credentials are present) if proxy is set.
func CurlWithProxy(spec model.RequestSpec, proxy *Proxy) string {
	var parts []string
	body := hasBody(spec)
	switch {
	case spec.Method == "HEAD":
		parts = append(parts, "curl -I "+shellQuote(exportURL(spec)))
	case (spec.Method == "GET" && !body) || (spec.Method == "POST" && body):
		parts = append(parts, "curl "+shellQuote(exportURL(spec)))
	default:
		parts = append(parts, "curl -X "+spec.Method+" "+shellQuote(exportURL(spec)))
	}
	for _, h := range exportHeaders(spec, true) {
		parts = append(parts, "-H "+shellQuote(h.key+": "+h.value))
	}
	if spec.Auth.Type == model.AuthBasic {
		parts = append(parts, "-u "+shellQuote(spec.Auth.Username+":"+spec.Auth.Password))
	}
	if body {
		switch spec.Body.Mode {
		case model.BodyJSON, model.BodyRaw:
			parts = append(parts, "--data-raw "+shellQuote(spec.Body.Raw))
		case model.BodyForm:
			for _, kv := range enabledForm(spec) {
				parts = append(parts, "--data-urlencode "+shellQuote(kv.Key+"="+kv.Value))
			}
		case model.BodyMultipart:
			for _, f := range enabledParts(spec) {
				if f.Type == "file" {
					v := f.Key + "=@" + fileName(f)
					if f.ContentType != "" {
						v += ";type=" + f.ContentType
					}
					parts = append(parts, "-F "+shellQuote(v))
				} else {
					parts = append(parts, "--form-string "+shellQuote(f.Key+"="+f.Value))
				}
			}
		}
	}
	if !spec.Options.VerifySSL {
		parts = append(parts, "-k")
	}
	if spec.Options.FollowRedirects {
		parts = append(parts, "-L")
	}
	if spec.Options.TimeoutMs > 0 && spec.Options.TimeoutMs != 30000 {
		parts = append(parts, fmt.Sprintf("--max-time %g", float64(spec.Options.TimeoutMs)/1000))
	}
	if proxy != nil {
		if proxyURL := strings.TrimSpace(proxy.URL); proxyURL != "" {
			parts = append(parts, "-x "+shellQuote(proxyURL))
			if proxy.Username != "" || proxy.Password != "" {
				parts = append(parts, "-U "+shellQuote(proxy.Username+":"+proxy.Password))
			}
		}
	}
	cmd := strings.Join(parts, " \\\n  ")
	if spec.Auth.Type == model.AuthSNAP {
		return "# " + snapExportComment + "\n" + cmd
	}
	return cmd
}

// --- JetBrains .http ---

const multipartBoundary = "WebAppBoundary"

// HTTPFile renders a JetBrains HTTP Client request block.
func HTTPFile(name string, spec model.RequestSpec) string {
	var b strings.Builder
	if name = strings.TrimSpace(name); name != "" {
		b.WriteString("### " + name + "\n")
	} else {
		b.WriteString("###\n")
	}
	if !spec.Options.FollowRedirects {
		b.WriteString("# @no-redirect\n")
	}
	if spec.Options.TimeoutMs > 0 && spec.Options.TimeoutMs != 30000 {
		fmt.Fprintf(&b, "# @timeout %d\n", (spec.Options.TimeoutMs+999)/1000)
	}
	if spec.Auth.Type == model.AuthSNAP {
		b.WriteString("# " + snapExportComment + "\n")
	}
	b.WriteString(spec.Method + " " + exportURL(spec) + "\n")
	for _, h := range exportHeaders(spec, true) {
		b.WriteString(h.key + ": " + h.value + "\n")
	}
	if spec.Auth.Type == model.AuthBasic {
		b.WriteString("Authorization: Basic " + spec.Auth.Username + " " + spec.Auth.Password + "\n")
	}
	if hasBody(spec) {
		switch spec.Body.Mode {
		case model.BodyJSON, model.BodyRaw:
			b.WriteString("\n" + spec.Body.Raw + "\n")
		case model.BodyForm:
			b.WriteString("Content-Type: application/x-www-form-urlencoded\n\n")
			var pairs []string
			for _, kv := range enabledForm(spec) {
				pairs = append(pairs, formEscape(kv.Key)+"="+formEscape(kv.Value))
			}
			b.WriteString(strings.Join(pairs, "&") + "\n")
		case model.BodyMultipart:
			b.WriteString("Content-Type: multipart/form-data; boundary=" + multipartBoundary + "\n\n")
			for _, f := range enabledParts(spec) {
				b.WriteString("--" + multipartBoundary + "\n")
				if f.Type == "file" {
					fmt.Fprintf(&b, "Content-Disposition: form-data; name=%q; filename=%q\n", f.Key, fileName(f))
					if f.ContentType != "" {
						b.WriteString("Content-Type: " + f.ContentType + "\n")
					}
					b.WriteString("\n< ./" + fileName(f) + "\n")
				} else {
					fmt.Fprintf(&b, "Content-Disposition: form-data; name=%q\n\n%s\n", f.Key, f.Value)
				}
			}
			b.WriteString("--" + multipartBoundary + "--\n")
		}
	}
	return b.String()
}

// --- Python requests ---

// Python renders a Python requests snippet.
func Python(spec model.RequestSpec) string {
	var b strings.Builder
	b.WriteString("import requests\n\n")
	b.WriteString("url = " + quote(exportURL(spec)) + "\n")

	hs := exportHeaders(spec, spec.Body.Mode != model.BodyJSON)
	args := []string{quote(spec.Method), "url"}
	if len(hs) > 0 {
		b.WriteString("\n")
		if spec.Auth.Type == model.AuthSNAP {
			b.WriteString("# " + snapExportComment + "\n")
		}
		b.WriteString("headers = {\n")
		for _, h := range hs {
			b.WriteString("    " + quote(h.key) + ": " + quote(h.value) + ",\n")
		}
		b.WriteString("}\n")
		args = append(args, "headers=headers")
	}

	if hasBody(spec) {
		switch spec.Body.Mode {
		case model.BodyJSON:
			if n, err := parseOrdered(spec.Body.Raw); err == nil {
				b.WriteString("\npayload = " + n.python("") + "\n")
				args = append(args, "json=payload")
			} else {
				// not valid JSON (e.g. unquoted {{vars}}): send as-is
				if len(hs) == 0 {
					b.WriteString("\nheaders = {\"Content-Type\": \"application/json\"}\n")
					args = append(args, "headers=headers")
				} else {
					b.WriteString("headers[\"Content-Type\"] = \"application/json\"\n")
				}
				b.WriteString("\npayload = " + quote(spec.Body.Raw) + "\n")
				args = append(args, "data=payload")
			}
		case model.BodyRaw:
			b.WriteString("\npayload = " + quote(spec.Body.Raw) + "\n")
			args = append(args, "data=payload")
		case model.BodyForm:
			b.WriteString("\npayload = [\n")
			for _, kv := range enabledForm(spec) {
				b.WriteString("    (" + quote(kv.Key) + ", " + quote(kv.Value) + "),\n")
			}
			b.WriteString("]\n")
			args = append(args, "data=payload")
		case model.BodyMultipart:
			var data, files []string
			for _, f := range enabledParts(spec) {
				if f.Type == "file" {
					ct := ""
					if f.ContentType != "" {
						ct = ", " + quote(f.ContentType)
					}
					files = append(files, fmt.Sprintf("    (%s, (%s, open(%s, \"rb\")%s)),", quote(f.Key), quote(fileName(f)), quote(fileName(f)), ct))
				} else {
					data = append(data, fmt.Sprintf("    (%s, %s),", quote(f.Key), quote(f.Value)))
				}
			}
			if len(data) > 0 {
				b.WriteString("\ndata = [\n" + strings.Join(data, "\n") + "\n]\n")
				args = append(args, "data=data")
			}
			if len(files) > 0 {
				b.WriteString("\nfiles = [\n" + strings.Join(files, "\n") + "\n]\n")
				args = append(args, "files=files")
			}
		}
	}
	if spec.Auth.Type == model.AuthBasic {
		args = append(args, fmt.Sprintf("auth=(%s, %s)", quote(spec.Auth.Username), quote(spec.Auth.Password)))
	}
	args = append(args, fmt.Sprintf("timeout=%g", float64(spec.Options.TimeoutMs)/1000))
	if !spec.Options.VerifySSL {
		args = append(args, "verify=False")
	}
	if !spec.Options.FollowRedirects {
		args = append(args, "allow_redirects=False")
	}
	b.WriteString("\nresponse = requests.request(\n    " + strings.Join(args, ",\n    ") + ",\n)\n\n")
	b.WriteString("print(response.status_code)\nprint(response.text)\n")
	return b.String()
}

// --- JavaScript fetch ---

// Fetch renders a JavaScript fetch snippet (ES modules / top-level await).
func Fetch(spec model.RequestSpec) string {
	var b strings.Builder
	var pre []string
	if spec.Auth.Type == model.AuthSNAP {
		pre = append(pre, "// "+snapExportComment)
	}
	var opts []string
	opts = append(opts, "method: "+quote(spec.Method))

	hs := exportHeaders(spec, true)
	var hlines []string
	for _, h := range hs {
		hlines = append(hlines, "    "+quote(h.key)+": "+quote(h.value)+",")
	}
	if spec.Auth.Type == model.AuthBasic {
		hlines = append(hlines, "    \"Authorization\": \"Basic \" + btoa("+quote(spec.Auth.Username+":"+spec.Auth.Password)+"),")
	}
	if len(hlines) > 0 {
		opts = append(opts, "headers: {\n"+strings.Join(hlines, "\n")+"\n  }")
	}

	if hasBody(spec) && spec.Method != "GET" && spec.Method != "HEAD" {
		switch spec.Body.Mode {
		case model.BodyJSON:
			if n, err := parseOrdered(spec.Body.Raw); err == nil {
				opts = append(opts, "body: JSON.stringify("+n.js("  ")+")")
			} else {
				opts = append(opts, "body: "+quote(spec.Body.Raw))
			}
		case model.BodyRaw:
			opts = append(opts, "body: "+quote(spec.Body.Raw))
		case model.BodyForm:
			var pairs []string
			for _, kv := range enabledForm(spec) {
				pairs = append(pairs, "    ["+quote(kv.Key)+", "+quote(kv.Value)+"],")
			}
			opts = append(opts, "body: new URLSearchParams([\n"+strings.Join(pairs, "\n")+"\n  ])")
		case model.BodyMultipart:
			pre = append(pre, "const formData = new FormData();")
			for _, f := range enabledParts(spec) {
				if f.Type == "file" {
					pre = append(pre, fmt.Sprintf("formData.append(%s, fileInput.files[0], %s); // pick the file yourself", quote(f.Key), quote(fileName(f))))
				} else {
					pre = append(pre, fmt.Sprintf("formData.append(%s, %s);", quote(f.Key), quote(f.Value)))
				}
			}
			opts = append(opts, "body: formData")
		}
	} else if hasBody(spec) {
		pre = append(pre, "// Note: fetch() does not allow a body on "+spec.Method+" requests.")
	}
	if !spec.Options.FollowRedirects {
		opts = append(opts, "redirect: \"manual\"")
	}
	if spec.Options.TimeoutMs > 0 {
		opts = append(opts, fmt.Sprintf("signal: AbortSignal.timeout(%d)", spec.Options.TimeoutMs))
	}
	if !spec.Options.VerifySSL {
		pre = append(pre, "// Note: SSL verification cannot be disabled from fetch().")
	}
	if len(pre) > 0 {
		b.WriteString(strings.Join(pre, "\n") + "\n\n")
	}
	b.WriteString("const response = await fetch(" + quote(exportURL(spec)) + ", {\n  " + strings.Join(opts, ",\n  ") + ",\n});\n\n")
	b.WriteString("console.log(response.status);\nconsole.log(await response.text());\n")
	return b.String()
}
