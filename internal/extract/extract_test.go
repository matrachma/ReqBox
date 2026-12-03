package extract

import (
	"testing"

	"github.com/matrachma/reqbox/internal/executor"
	"github.com/matrachma/reqbox/internal/model"
)

func TestApply(t *testing.T) {
	resp := &executor.Response{
		Status:       201,
		Body:         `{"access_token":"tok123","user":{"id":7,"roles":["a","b"]}}`,
		BodyEncoding: "utf8",
		Headers:      []executor.Header{{Name: "X-Request-Id", Value: "rid"}},
	}
	rules := []model.Extraction{
		{Source: "body", Path: "$.access_token", Variable: "{{token}}", Enabled: true},
		{Source: "body", Path: "user.id", Variable: "uid", Enabled: true},
		{Source: "body", Path: "$.user.roles", Variable: "roles", Enabled: true},
		{Source: "header", Path: "x-request-id", Variable: "rid", Enabled: true},
		{Source: "status", Variable: "code", Enabled: true},
		{Source: "body", Path: "$.missing", Variable: "m", Enabled: true},
		{Source: "body", Path: "$.access_token", Variable: "off", Enabled: false},
	}
	res := Apply(rules, resp)
	want := []struct {
		v, val string
		ok     bool
	}{
		{"token", "tok123", true},
		{"uid", "7", true},
		{"roles", `["a","b"]`, true},
		{"rid", "rid", true},
		{"code", "201", true},
		{"m", "", false},
	}
	if len(res) != len(want) {
		t.Fatalf("got %d results: %+v", len(res), res)
	}
	for i, w := range want {
		if res[i].Variable != w.v || res[i].Value != w.val || res[i].OK != w.ok {
			t.Errorf("result %d = %+v, want %+v", i, res[i], w)
		}
	}

	res = Apply(rules[:1], &executor.Response{Body: "<html>", BodyEncoding: "utf8"})
	if res[0].OK || res[0].Error == "" {
		t.Errorf("expected JSON error, got %+v", res[0])
	}
}
