// Package extract applies response-to-variable extraction rules.
package extract

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/matrachma/reqbox/internal/executor"
	"github.com/matrachma/reqbox/internal/jsonpath"
	"github.com/matrachma/reqbox/internal/model"
)

// Result is the outcome of one rule.
type Result struct {
	Variable string `json:"variable"`
	Source   string `json:"source"`
	Path     string `json:"path"`
	Value    string `json:"value"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
}

// Apply evaluates enabled rules against the response.
func Apply(rules []model.Extraction, resp *executor.Response) []Result {
	var (
		doc     any
		docErr  error
		decoded bool
	)
	results := []Result{}
	for _, rule := range rules {
		variable := strings.TrimSpace(strings.Trim(strings.TrimSpace(rule.Variable), "{}"))
		if !rule.Enabled || variable == "" {
			continue
		}
		res := Result{Variable: variable, Source: rule.Source, Path: rule.Path}
		switch rule.Source {
		case "header":
			if v, ok := resp.HeaderValue(strings.TrimSpace(rule.Path)); ok {
				res.Value, res.OK = v, true
			} else {
				res.Error = fmt.Sprintf("header %q not found", rule.Path)
			}
		case "status":
			res.Value, res.OK = strconv.Itoa(resp.Status), true
		default: // body
			if !decoded {
				decoded = true
				if resp.BodyEncoding != "utf8" {
					docErr = fmt.Errorf("response body is binary")
				} else {
					dec := json.NewDecoder(strings.NewReader(resp.Body))
					dec.UseNumber()
					docErr = dec.Decode(&doc)
					if docErr != nil {
						docErr = fmt.Errorf("response body is not valid JSON")
					}
				}
			}
			if docErr != nil {
				res.Error = docErr.Error()
				break
			}
			matches, err := jsonpath.Query(doc, rule.Path)
			if err != nil {
				res.Error = err.Error()
				break
			}
			if len(matches) == 0 {
				res.Error = "no match for " + rule.Path
				break
			}
			res.Value, res.OK = jsonpath.Format(matches[0]), true
		}
		results = append(results, res)
	}
	return results
}
