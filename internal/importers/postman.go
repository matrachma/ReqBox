package importers

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/matrachma/reqbox/internal/model"
)

type pmCollection struct {
	Info struct {
		Name        string          `json:"name"`
		Schema      string          `json:"schema"`
		Description json.RawMessage `json:"description"`
	} `json:"info"`
	Item     []pmItem     `json:"item"`
	Auth     *pmAuth      `json:"auth"`
	Variable []pmVariable `json:"variable"`
}

type pmItem struct {
	Name    string          `json:"name"`
	Item    []pmItem        `json:"item"`
	Request json.RawMessage `json:"request"`
	Auth    *pmAuth         `json:"auth"`
}

type pmVariable struct {
	Key      string `json:"key"`
	Value    any    `json:"value"`
	Type     string `json:"type"`
	Disabled bool   `json:"disabled"`
	Enabled  *bool  `json:"enabled"`
}

type pmKV struct {
	Key         string `json:"key"`
	Value       any    `json:"value"`
	Disabled    bool   `json:"disabled"`
	Type        string `json:"type"`
	Src         any    `json:"src"`
	ContentType string `json:"contentType"`
}

type pmAuth struct {
	Type   string          `json:"type"`
	Bearer json.RawMessage `json:"bearer"`
	Basic  json.RawMessage `json:"basic"`
	APIKey json.RawMessage `json:"apikey"`
}

type pmURL struct {
	Raw      string `json:"raw"`
	Protocol string `json:"protocol"`
	Host     any    `json:"host"`
	Port     string `json:"port"`
	Path     any    `json:"path"`
	Query    []pmKV `json:"query"`
	Variable []pmKV `json:"variable"`
}

type pmRequest struct {
	Method string          `json:"method"`
	Header json.RawMessage `json:"header"`
	URL    json.RawMessage `json:"url"`
	Body   *struct {
		Mode       string `json:"mode"`
		Raw        string `json:"raw"`
		Disabled   bool   `json:"disabled"`
		URLEncoded []pmKV `json:"urlencoded"`
		FormData   []pmKV `json:"formdata"`
		GraphQL    *struct {
			Query     string `json:"query"`
			Variables any    `json:"variables"`
		} `json:"graphql"`
		File *struct {
			Src any `json:"src"`
		} `json:"file"`
		Options struct {
			Raw struct {
				Language string `json:"language"`
			} `json:"raw"`
		} `json:"options"`
	} `json:"body"`
	Auth *pmAuth `json:"auth"`
}

func str(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64, bool:
		return fmt.Sprint(t)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// authParams reads v2.1 ([{key,value}]) or v2.0 ({key: value}) auth params.
func authParams(raw json.RawMessage) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 {
		return out
	}
	var list []pmKV
	if err := json.Unmarshal(raw, &list); err == nil {
		for _, kv := range list {
			out[kv.Key] = str(kv.Value)
		}
		return out
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err == nil {
		for k, v := range m {
			out[k] = str(v)
		}
	}
	return out
}

// convertAuth converts a Postman auth block. nil => inherit from parent.
func convertAuth(a *pmAuth) *model.Auth {
	if a == nil || a.Type == "" {
		return nil
	}
	switch a.Type {
	case "noauth":
		return &model.Auth{Type: model.AuthNone}
	case "bearer":
		p := authParams(a.Bearer)
		return &model.Auth{Type: model.AuthBearer, Token: p["token"]}
	case "basic":
		p := authParams(a.Basic)
		return &model.Auth{Type: model.AuthBasic, Username: p["username"], Password: p["password"]}
	case "apikey":
		p := authParams(a.APIKey)
		in := "header"
		if p["in"] == "query" {
			in = "query"
		}
		return &model.Auth{Type: model.AuthAPIKey, Key: p["key"], Value: p["value"], In: in}
	}
	// unsupported types (oauth2, digest, ...) => none
	return &model.Auth{Type: model.AuthNone}
}

func joinParts(v any, sep string) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		parts := make([]string, 0, len(t))
		for _, p := range t {
			if m, ok := p.(map[string]any); ok { // path segment objects {value: ...}
				parts = append(parts, str(m["value"]))
				continue
			}
			parts = append(parts, str(p))
		}
		return strings.Join(parts, sep)
	}
	return ""
}

func convertURL(raw json.RawMessage) (string, []model.KV) {
	params := []model.KV{}
	if len(raw) == 0 {
		return "", params
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s, params
	}
	var u pmURL
	if err := json.Unmarshal(raw, &u); err != nil {
		return "", params
	}
	full := u.Raw
	if full == "" {
		host := joinParts(u.Host, ".")
		if u.Port != "" {
			host += ":" + u.Port
		}
		full = host
		if p := joinParts(u.Path, "/"); p != "" {
			full += "/" + p
		}
		if u.Protocol != "" {
			full = u.Protocol + "://" + full
		}
		var q []string
		for _, kv := range u.Query {
			if !kv.Disabled {
				q = append(q, kv.Key+"="+str(kv.Value))
			}
		}
		if len(q) > 0 {
			full += "?" + strings.Join(q, "&")
		}
	}
	// Keep disabled params so they can be toggled back on in the UI.
	for _, kv := range u.Query {
		params = append(params, model.KV{Key: kv.Key, Value: str(kv.Value), Enabled: !kv.Disabled})
	}
	// Substitute :pathVariables that have values.
	for _, v := range u.Variable {
		if val := str(v.Value); val != "" && v.Key != "" {
			full = replacePathVar(full, v.Key, val)
		}
	}
	return full, params
}

func replacePathVar(u, key, val string) string {
	base, rest, hasRest := strings.Cut(u, "?")
	segs := strings.Split(base, "/")
	for i, s := range segs {
		if s == ":"+key {
			segs[i] = val
		}
	}
	base = strings.Join(segs, "/")
	if hasRest {
		return base + "?" + rest
	}
	return base
}

func convertHeaders(raw json.RawMessage) []model.KV {
	out := []model.KV{}
	if len(raw) == 0 {
		return out
	}
	var list []pmKV
	if err := json.Unmarshal(raw, &list); err == nil {
		for _, h := range list {
			out = append(out, model.KV{Key: h.Key, Value: str(h.Value), Enabled: !h.Disabled})
		}
		return out
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		for _, line := range strings.Split(s, "\n") {
			if k, v, ok := strings.Cut(line, ":"); ok {
				out = append(out, model.KV{Key: strings.TrimSpace(k), Value: strings.TrimSpace(v), Enabled: true})
			}
		}
	}
	return out
}

func convertRequest(raw json.RawMessage, inherited model.Auth) model.RequestSpec {
	spec := model.NewRequestSpec()
	spec.Auth = inherited
	var asString string
	if err := json.Unmarshal(raw, &asString); err == nil {
		spec.URL = asString
		return spec
	}
	var r pmRequest
	if err := json.Unmarshal(raw, &r); err != nil {
		return spec
	}
	if r.Method != "" {
		spec.Method = strings.ToUpper(r.Method)
	}
	spec.URL, spec.Params = convertURL(r.URL)
	spec.Headers = convertHeaders(r.Header)
	if a := convertAuth(r.Auth); a != nil {
		spec.Auth = *a
	}
	if b := r.Body; b != nil && !b.Disabled {
		switch b.Mode {
		case "raw":
			lang := strings.ToLower(b.Options.Raw.Language)
			ct, _ := spec.HeaderValue("Content-Type")
			switch {
			case lang == "json" || strings.Contains(strings.ToLower(ct), "json"):
				spec.Body = model.Body{Mode: model.BodyJSON, Raw: b.Raw}
			case lang == "xml":
				spec.Body = model.Body{Mode: model.BodyRaw, Raw: b.Raw, ContentType: "application/xml"}
			case lang == "html":
				spec.Body = model.Body{Mode: model.BodyRaw, Raw: b.Raw, ContentType: "text/html"}
			case lang == "javascript":
				spec.Body = model.Body{Mode: model.BodyRaw, Raw: b.Raw, ContentType: "application/javascript"}
			default:
				spec.Body = model.Body{Mode: model.BodyRaw, Raw: b.Raw, ContentType: ct}
			}
		case "urlencoded":
			form := []model.KV{}
			for _, kv := range b.URLEncoded {
				form = append(form, model.KV{Key: kv.Key, Value: str(kv.Value), Enabled: !kv.Disabled})
			}
			spec.Body = model.Body{Mode: model.BodyForm, Form: form}
		case "formdata":
			fields := []model.MultipartField{}
			for _, kv := range b.FormData {
				f := model.MultipartField{Key: kv.Key, Value: str(kv.Value), Type: "text", Enabled: !kv.Disabled, ContentType: kv.ContentType}
				if kv.Type == "file" {
					f.Type = "file"
					f.Value = ""
					src := str(kv.Src)
					if i := strings.LastIndexAny(src, `/\`); i >= 0 {
						src = src[i+1:]
					}
					f.FileName = strings.Trim(src, `[]"`)
				}
				fields = append(fields, f)
			}
			spec.Body = model.Body{Mode: model.BodyMultipart, Multipart: fields}
		case "graphql":
			if b.GraphQL != nil {
				payload := map[string]any{"query": b.GraphQL.Query}
				if vs, ok := b.GraphQL.Variables.(string); ok && strings.TrimSpace(vs) != "" {
					var parsed any
					if json.Unmarshal([]byte(vs), &parsed) == nil {
						payload["variables"] = parsed
					}
				} else if b.GraphQL.Variables != nil {
					payload["variables"] = b.GraphQL.Variables
				}
				out, _ := json.MarshalIndent(payload, "", "  ")
				spec.Body = model.Body{Mode: model.BodyJSON, Raw: string(out)}
			}
		}
	}
	return spec
}

func convertItems(items []pmItem, inherited model.Auth) ([]model.FolderDoc, []model.RequestDoc) {
	folders := []model.FolderDoc{}
	reqs := []model.RequestDoc{}
	for _, it := range items {
		if it.Item != nil || len(it.Request) == 0 {
			auth := inherited
			if a := convertAuth(it.Auth); a != nil {
				auth = *a
			}
			sub, subReqs := convertItems(it.Item, auth)
			folders = append(folders, model.FolderDoc{Name: it.Name, Folders: sub, Requests: subReqs})
			continue
		}
		spec := convertRequest(it.Request, inherited)
		name := it.Name
		if name == "" {
			name = spec.Method + " " + spec.URL
		}
		reqs = append(reqs, model.RequestDoc{Name: name, Spec: spec})
	}
	return folders, reqs
}

// ParsePostmanCollection parses a Postman Collection v2.0/v2.1 document. If
// the collection defines variables, they are returned as an environment.
func ParsePostmanCollection(data []byte) (model.CollectionDoc, *model.EnvironmentDoc, error) {
	var c pmCollection
	if err := json.Unmarshal(data, &c); err != nil {
		return model.CollectionDoc{}, nil, fmt.Errorf("invalid Postman collection JSON: %w", err)
	}
	if c.Item == nil && c.Info.Name == "" {
		return model.CollectionDoc{}, nil, errors.New("not a Postman collection (missing info/item)")
	}
	if c.Info.Schema != "" && strings.Contains(c.Info.Schema, "v1.") {
		return model.CollectionDoc{}, nil, errors.New("Postman collection v1 is not supported; re-export as v2.1")
	}
	root := model.Auth{Type: model.AuthNone}
	if a := convertAuth(c.Auth); a != nil {
		root = *a
	}
	doc := model.CollectionDoc{Name: c.Info.Name}
	var desc string
	if json.Unmarshal(c.Info.Description, &desc) == nil {
		doc.Description = desc
	}
	doc.Folders, doc.Requests = convertItems(c.Item, root)

	var env *model.EnvironmentDoc
	if len(c.Variable) > 0 {
		env = &model.EnvironmentDoc{Name: doc.Name + " (collection variables)"}
		for _, v := range c.Variable {
			if v.Key == "" {
				continue
			}
			enabled := !v.Disabled
			if v.Enabled != nil {
				enabled = *v.Enabled
			}
			env.Variables = append(env.Variables, model.Variable{Key: v.Key, Value: str(v.Value), Secret: v.Type == "secret", Enabled: enabled})
		}
	}
	return doc, env, nil
}

// ParsePostmanEnvironment parses a Postman environment export.
func ParsePostmanEnvironment(data []byte) (model.EnvironmentDoc, error) {
	var e struct {
		Name   string       `json:"name"`
		Values []pmVariable `json:"values"`
	}
	if err := json.Unmarshal(data, &e); err != nil {
		return model.EnvironmentDoc{}, fmt.Errorf("invalid Postman environment JSON: %w", err)
	}
	if e.Values == nil {
		return model.EnvironmentDoc{}, errors.New("not a Postman environment (missing values)")
	}
	doc := model.EnvironmentDoc{Name: e.Name, Variables: []model.Variable{}}
	for _, v := range e.Values {
		if v.Key == "" {
			continue
		}
		enabled := !v.Disabled
		if v.Enabled != nil {
			enabled = *v.Enabled
		}
		doc.Variables = append(doc.Variables, model.Variable{Key: v.Key, Value: str(v.Value), Secret: v.Type == "secret", Enabled: enabled})
	}
	return doc, nil
}
