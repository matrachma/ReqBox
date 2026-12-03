package importers

import (
	"testing"

	"github.com/matrachma/reqbox/internal/model"
)

const httpFile = `@host = https://api.example.com
@user = admin

### Get users
GET {{host}}/users
    ?page=1
    &limit=10
Accept: application/json
Authorization: Bearer {{token}}

### Create user
# @name createUser
POST {{host}}/users HTTP/1.1
Content-Type: application/json

{
  "name": "Ann"
}

> {%
  client.global.set("id", response.body.id);
%}

###
# @no-redirect
PUT {{host}}/login
Content-Type: application/x-www-form-urlencoded
Authorization: Basic {{user}} secret

user=a&
pass=b%20c

### Upload
POST {{host}}/upload
Content-Type: multipart/form-data; boundary=WebAppBoundary

--WebAppBoundary
Content-Disposition: form-data; name="title"

Holiday
--WebAppBoundary
Content-Disposition: form-data; name="photo"; filename="photo.jpg"
Content-Type: image/jpeg

< ./photo.jpg
--WebAppBoundary--

### Bare URL
https://example.com/health

### XML
POST https://example.com/soap
Content-Type: text/xml
// comment in headers

<Envelope/>
<> 2024-01-01T000000.200.xml
`

func TestParseHTTPFile(t *testing.T) {
	doc, env, err := ParseHTTPFile("api.http", httpFile)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Name != "api" || len(doc.Requests) != 6 {
		t.Fatalf("got %d requests: %+v", len(doc.Requests), doc.Requests)
	}
	if env == nil || len(env.Variables) != 2 || env.Variables[0].Value != "https://api.example.com" {
		t.Errorf("env = %+v", env)
	}

	r := doc.Requests[0]
	if r.Name != "Get users" || r.Spec.URL != "{{host}}/users?page=1&limit=10" || r.Spec.Auth.Type != model.AuthBearer ||
		r.Spec.Auth.Token != "{{token}}" || len(r.Spec.Headers) != 1 {
		t.Errorf("req0 = %+v", r)
	}

	r = doc.Requests[1]
	if r.Name != "createUser" || r.Spec.Method != "POST" || r.Spec.Body.Mode != model.BodyJSON ||
		r.Spec.Body.Raw != "{\n  \"name\": \"Ann\"\n}" || len(r.Spec.Headers) != 0 {
		t.Errorf("req1 = %+v body=%q", r, r.Spec.Body.Raw)
	}

	r = doc.Requests[2]
	if r.Name != "PUT {{host}}/login" || r.Spec.Options.FollowRedirects || r.Spec.Body.Mode != model.BodyForm ||
		len(r.Spec.Body.Form) != 2 || r.Spec.Body.Form[1].Value != "b c" ||
		r.Spec.Auth.Type != model.AuthBasic || r.Spec.Auth.Username != "{{user}}" || r.Spec.Auth.Password != "secret" {
		t.Errorf("req2 = %+v", r)
	}

	r = doc.Requests[3]
	mp := r.Spec.Body.Multipart
	if r.Spec.Body.Mode != model.BodyMultipart || len(mp) != 2 || mp[0].Value != "Holiday" ||
		mp[1].Type != "file" || mp[1].FileName != "photo.jpg" || mp[1].ContentType != "image/jpeg" {
		t.Errorf("req3 = %+v", r.Spec.Body)
	}

	if r = doc.Requests[4]; r.Spec.Method != "GET" || r.Spec.URL != "https://example.com/health" {
		t.Errorf("req4 = %+v", r)
	}
	if r = doc.Requests[5]; r.Spec.Body.Mode != model.BodyRaw || r.Spec.Body.ContentType != "text/xml" || r.Spec.Body.Raw != "<Envelope/>" {
		t.Errorf("req5 = %+v", r.Spec.Body)
	}
}

func TestParseHTTPFileEmpty(t *testing.T) {
	if _, _, err := ParseHTTPFile("x.http", "# just a comment\n"); err == nil {
		t.Error("expected error")
	}
}
