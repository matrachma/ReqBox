package importers

import (
	"testing"

	"github.com/matrachma/reqbox/internal/model"
)

const postmanCollection = `{
  "info": {"name": "Shop API", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "auth": {"type": "bearer", "bearer": [{"key": "token", "value": "{{token}}", "type": "string"}]},
  "variable": [{"key": "baseUrl", "value": "https://shop.example.com"}, {"key": "apiSecret", "value": "s", "type": "secret"}],
  "item": [
    {
      "name": "Auth",
      "auth": {"type": "noauth"},
      "item": [
        {
          "name": "Login",
          "request": {
            "method": "POST",
            "header": [{"key": "Content-Type", "value": "application/json"}],
            "url": {"raw": "{{baseUrl}}/login", "host": ["{{baseUrl}}"], "path": ["login"]},
            "body": {"mode": "raw", "raw": "{\"user\":\"a\"}", "options": {"raw": {"language": "json"}}}
          }
        }
      ]
    },
    {
      "name": "Products",
      "item": [
        {
          "name": "Nested",
          "item": [
            {
              "name": "Get product",
              "request": {
                "method": "GET",
                "header": [{"key": "X-Debug", "value": "1", "disabled": true}],
                "url": {
                  "raw": "{{baseUrl}}/products/:id?expand=true",
                  "host": ["{{baseUrl}}"], "path": ["products", ":id"],
                  "query": [{"key": "expand", "value": "true"}, {"key": "lang", "value": "en", "disabled": true}],
                  "variable": [{"key": "id", "value": "42"}]
                }
              }
            }
          ]
        },
        {
          "name": "Upload",
          "request": {
            "method": "POST",
            "url": "{{baseUrl}}/upload",
            "auth": {"type": "apikey", "apikey": [{"key": "key", "value": "X-Api-Key"}, {"key": "value", "value": "k"}, {"key": "in", "value": "header"}]},
            "body": {"mode": "formdata", "formdata": [{"key": "title", "value": "t", "type": "text"}, {"key": "img", "type": "file", "src": "/home/me/pic.jpg"}]}
          }
        },
        {
          "name": "Form",
          "request": {
            "method": "PUT",
            "url": {"protocol": "https", "host": ["api", "example", "com"], "path": ["v1", "form"], "query": [{"key": "a", "value": "1"}]},
            "auth": {"type": "basic", "basic": {"username": "u", "password": "p"}},
            "body": {"mode": "urlencoded", "urlencoded": [{"key": "x", "value": "1"}, {"key": "y", "value": "2", "disabled": true}]}
          }
        },
        {
          "name": "GraphQL",
          "request": {
            "method": "POST",
            "url": "{{baseUrl}}/graphql",
            "body": {"mode": "graphql", "graphql": {"query": "{ me { id } }", "variables": "{\"a\":1}"}}
          }
        }
      ]
    },
    {"name": "Plain string request", "request": "https://example.com/ping"}
  ]
}`

func TestParsePostmanCollection(t *testing.T) {
	doc, env, err := ParsePostmanCollection([]byte(postmanCollection))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Name != "Shop API" || len(doc.Folders) != 2 || len(doc.Requests) != 1 || doc.CountRequests() != 6 {
		t.Fatalf("structure: %+v", doc)
	}
	login := doc.Folders[0].Requests[0].Spec
	if login.Method != "POST" || login.URL != "{{baseUrl}}/login" || login.Body.Mode != model.BodyJSON || login.Auth.Type != model.AuthNone {
		t.Errorf("login = %+v", login)
	}
	get := doc.Folders[1].Folders[0].Requests[0].Spec
	if get.URL != "{{baseUrl}}/products/42?expand=true" || len(get.Params) != 2 || get.Params[1].Enabled {
		t.Errorf("get url/params = %s %+v", get.URL, get.Params)
	}
	if get.Auth.Type != model.AuthBearer || get.Auth.Token != "{{token}}" {
		t.Errorf("inherited auth = %+v", get.Auth)
	}
	if get.Headers[0].Enabled {
		t.Errorf("disabled header imported as enabled")
	}
	up := doc.Folders[1].Requests[0].Spec
	if up.Auth.Type != model.AuthAPIKey || up.Auth.Key != "X-Api-Key" || up.Body.Mode != model.BodyMultipart ||
		up.Body.Multipart[1].Type != "file" || up.Body.Multipart[1].FileName != "pic.jpg" {
		t.Errorf("upload = %+v / %+v", up.Auth, up.Body)
	}
	form := doc.Folders[1].Requests[1].Spec
	if form.URL != "https://api.example.com/v1/form?a=1" || form.Auth.Type != model.AuthBasic || form.Auth.Username != "u" ||
		form.Body.Mode != model.BodyForm || form.Body.Form[1].Enabled {
		t.Errorf("form = %s %+v %+v", form.URL, form.Auth, form.Body)
	}
	gql := doc.Folders[1].Requests[2].Spec
	if gql.Body.Mode != model.BodyJSON || gql.Body.Raw == "" {
		t.Errorf("graphql = %+v", gql.Body)
	}
	if doc.Requests[0].Spec.URL != "https://example.com/ping" {
		t.Errorf("string request = %+v", doc.Requests[0])
	}
	if env == nil || len(env.Variables) != 2 || !env.Variables[1].Secret {
		t.Errorf("collection vars env = %+v", env)
	}
}

func TestParsePostmanEnvironment(t *testing.T) {
	env, err := ParsePostmanEnvironment([]byte(`{"name":"Prod","values":[
		{"key":"baseUrl","value":"https://x","enabled":true},
		{"key":"token","value":"t","type":"secret","enabled":true},
		{"key":"off","value":"1","enabled":false}],"_postman_variable_scope":"environment"}`))
	if err != nil {
		t.Fatal(err)
	}
	if env.Name != "Prod" || len(env.Variables) != 3 || !env.Variables[1].Secret || env.Variables[2].Enabled {
		t.Errorf("env = %+v", env)
	}
	if _, err := ParsePostmanEnvironment([]byte(`{"name":"x"}`)); err == nil {
		t.Error("expected error for missing values")
	}
}
