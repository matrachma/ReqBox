package snap

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/matrachma/reqbox/internal/model"
)

var jsonPathIdentRe = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$-]*$`)

// detectForbiddenWarnings walks a valid JSON payload in source key order and
// emits warnings for any object member whose value is null, "", {}, or [].
func detectForbiddenWarnings(raw string) []model.SignatureWarning {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()

	var warnings []model.SignatureWarning
	if err := walkValueWarnings(dec, "$", false, &warnings); err != nil {
		return warnings
	}
	return warnings
}

func walkValueWarnings(dec *json.Decoder, path string, isObjMember bool, warnings *[]model.SignatureWarning) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	switch v := tok.(type) {
	case json.Delim:
		switch v {
		case '{':
			count := 0
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return err
				}
				key, ok := keyTok.(string)
				if !ok {
					return fmt.Errorf("expected object key string, got %T", keyTok)
				}
				if err := walkValueWarnings(dec, formatJSONPathMember(path, key), true, warnings); err != nil {
					return err
				}
				count++
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
			if isObjMember && count == 0 {
				*warnings = append(*warnings, model.SignatureWarning{
					Path:    path,
					Message: "SNAP forbids empty object {} values (sent unchanged)",
				})
			}
		case '[':
			idx := 0
			for dec.More() {
				if err := walkValueWarnings(dec, path+"["+strconv.Itoa(idx)+"]", false, warnings); err != nil {
					return err
				}
				idx++
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
			if isObjMember && idx == 0 {
				*warnings = append(*warnings, model.SignatureWarning{
					Path:    path,
					Message: "SNAP forbids empty array [] values (sent unchanged)",
				})
			}
		}
	case nil:
		if isObjMember {
			*warnings = append(*warnings, model.SignatureWarning{
				Path:    path,
				Message: "SNAP forbids null values (sent unchanged)",
			})
		}
	case string:
		if isObjMember && v == "" {
			*warnings = append(*warnings, model.SignatureWarning{
				Path:    path,
				Message: `SNAP forbids empty string "" values (sent unchanged)`,
			})
		}
	}
	return nil
}

func formatJSONPathMember(parent, key string) string {
	if jsonPathIdentRe.MatchString(key) {
		return parent + "." + key
	}
	return parent + "['" + escapeJSONPathKey(key) + "']"
}

func escapeJSONPathKey(key string) string {
	var b strings.Builder
	for i := 0; i < len(key); i++ {
		switch key[i] {
		case '\\':
			b.WriteString(`\\`)
		case '\'':
			b.WriteString(`\'`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(key[i])
		}
	}
	return b.String()
}
