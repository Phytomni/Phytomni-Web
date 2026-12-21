package citation

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

var (
	c3IDPattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	c3SHA256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

func c3JoinPath(parent, child string) string {
	if parent == "" {
		return child
	}
	return parent + "." + child
}

func c3AsObject(val any, path string) (map[string]any, error) {
	obj, ok := val.(map[string]any)
	if !ok || obj == nil {
		return nil, newC3Error(C3ReasonInvalidFormat, path, "expected JSON object")
	}
	return obj, nil
}

func c3RejectUnknownKeys(obj map[string]any, path string, allowed map[string]struct{}) error {
	for k := range obj {
		if _, ok := allowed[k]; !ok {
			return newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, k), "unknown or disallowed key %q", k)
		}
	}
	return nil
}

func c3KeySet(keys ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		set[k] = struct{}{}
	}
	return set
}

func c3RequireKey(obj map[string]any, path, key string) (any, error) {
	v, ok := obj[key]
	if !ok {
		return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "missing required key %q", key)
	}
	return v, nil
}

func c3ReqString(obj map[string]any, path, key string) (string, error) {
	v, err := c3RequireKey(obj, path, key)
	if err != nil {
		return "", err
	}
	s, ok := v.(string)
	if !ok {
		return "", newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "expected string")
	}
	return s, nil
}

func c3ReqNonBlankString(obj map[string]any, path, key string) (string, error) {
	s, err := c3ReqString(obj, path, key)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(s) == "" {
		return "", newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "string must not be blank")
	}
	return s, nil
}

func c3OptNonBlankString(obj map[string]any, path, key string, required bool) (*string, error) {
	v, exists := obj[key]
	if !exists {
		if required {
			return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "missing required key %q", key)
		}
		return nil, nil
	}
	if v == nil {
		return nil, nil
	}
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "expected non-blank string or null")
	}
	return &s, nil
}

func c3ReqBool(obj map[string]any, path, key string) (bool, error) {
	v, err := c3RequireKey(obj, path, key)
	if err != nil {
		return false, err
	}
	b, ok := v.(bool)
	if !ok {
		return false, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "expected boolean")
	}
	return b, nil
}

func c3OptBool(obj map[string]any, path, key string, required bool) (*bool, error) {
	v, exists := obj[key]
	if !exists {
		if required {
			return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "missing required key %q", key)
		}
		return nil, nil
	}
	if v == nil {
		return nil, nil
	}
	b, ok := v.(bool)
	if !ok {
		return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "expected boolean or null")
	}
	return &b, nil
}

func c3ReqInt64(obj map[string]any, path, key string, minVal int64) (int64, error) {
	v, err := c3RequireKey(obj, path, key)
	if err != nil {
		return 0, err
	}
	i, ok := v.(int64)
	if !ok {
		return 0, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "expected strict integer")
	}
	if i < minVal {
		return 0, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "integer %d < %d", i, minVal)
	}
	return i, nil
}

func c3OptInt64(obj map[string]any, path, key string, minVal int64, required bool) (*int64, error) {
	v, exists := obj[key]
	if !exists {
		if required {
			return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "missing required key %q", key)
		}
		return nil, nil
	}
	if v == nil {
		return nil, nil
	}
	i, ok := v.(int64)
	if !ok {
		return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "expected strict integer or null")
	}
	if i < minVal {
		return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "integer %d < %d", i, minVal)
	}
	return &i, nil
}

func c3ReqArray(obj map[string]any, path, key string) ([]any, error) {
	v, err := c3RequireKey(obj, path, key)
	if err != nil {
		return nil, err
	}
	arr, ok := v.([]any)
	if !ok || arr == nil {
		return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "expected array")
	}
	return arr, nil
}

func c3ReqID(obj map[string]any, path, key string) (string, error) {
	s, err := c3ReqString(obj, path, key)
	if err != nil {
		return "", err
	}
	if !c3IDPattern.MatchString(s) {
		return "", newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "invalid identifier %q", s)
	}
	return s, nil
}

func c3OptID(obj map[string]any, path, key string, required bool) (*string, error) {
	s, err := c3OptNonBlankString(obj, path, key, required)
	if err != nil || s == nil {
		return s, err
	}
	if !c3IDPattern.MatchString(*s) {
		return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "invalid identifier %q", *s)
	}
	return s, nil
}

func c3ReqSHA256(obj map[string]any, path, key string) (string, error) {
	s, err := c3ReqString(obj, path, key)
	if err != nil {
		return "", err
	}
	if !c3SHA256Pattern.MatchString(s) {
		return "", newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "invalid lowercase sha256 digest")
	}
	return s, nil
}

func c3OptSHA256(obj map[string]any, path, key string, required bool) (*string, error) {
	s, err := c3OptNonBlankString(obj, path, key, required)
	if err != nil || s == nil {
		return s, err
	}
	if !c3SHA256Pattern.MatchString(*s) {
		return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "invalid lowercase sha256 digest")
	}
	return s, nil
}

func c3CheckEnum(val, path string, allowed ...string) error {
	for _, a := range allowed {
		if val == a {
			return nil
		}
	}
	return newC3Error(C3ReasonInvalidFormat, path, "invalid enum value %q", val)
}

func c3ReqEnum(obj map[string]any, path, key string, allowed ...string) (string, error) {
	s, err := c3ReqString(obj, path, key)
	if err != nil {
		return "", err
	}
	if err := c3CheckEnum(s, c3JoinPath(path, key), allowed...); err != nil {
		return "", err
	}
	return s, nil
}

func c3OptEnum(obj map[string]any, path, key string, required bool, allowed ...string) (*string, error) {
	v, exists := obj[key]
	if !exists {
		if required {
			return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "missing required key %q", key)
		}
		return nil, nil
	}
	if v == nil {
		return nil, nil
	}
	s, ok := v.(string)
	if !ok {
		return nil, newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, key), "expected string or null")
	}
	if err := c3CheckEnum(s, c3JoinPath(path, key), allowed...); err != nil {
		return nil, err
	}
	return &s, nil
}

func c3ValidateVersionTriplet(version, versionSource *string, versionByteLen *int64, path string) error {
	if version != nil && versionSource == nil {
		return newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "version_source"), "version_source is required when version is set")
	}
	if version == nil && versionSource != nil {
		return newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "version"), "version is required when version_source is set")
	}
	if versionSource != nil && *versionSource == "content_hash" {
		if !c3SHA256Pattern.MatchString(*version) {
			return newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "version"), "content_hash version must be lowercase sha256")
		}
		if versionByteLen == nil || *versionByteLen < 1 {
			return newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "version_byte_length"), "positive version_byte_length is required for content_hash")
		}
		return nil
	}
	if versionByteLen != nil {
		return newC3Error(C3ReasonInvalidFormat, c3JoinPath(path, "version_byte_length"), "version_byte_length is forbidden unless version_source is content_hash")
	}
	return nil
}

func c3SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func c3PtrStrEqual(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func c3PtrStrVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func c3AnswerIdentityEqual(a, b C3AnswerIdentity) bool {
	if a.Kind != b.Kind || a.AnswerSHA256 != b.AnswerSHA256 {
		return false
	}
	if a.Kind == "non_v2" {
		return a.AnswerID == b.AnswerID
	}
	if a.ExecutionID != b.ExecutionID || a.MessageID != b.MessageID {
		return false
	}
	if a.OutputRevision == nil || b.OutputRevision == nil {
		return a.OutputRevision == b.OutputRevision
	}
	return *a.OutputRevision == *b.OutputRevision
}

func c3ReqStringArray(obj map[string]any, path, key string, allowEmpty bool, idPattern bool) ([]string, error) {
	arr, err := c3ReqArray(obj, path, key)
	if err != nil {
		return nil, err
	}
	fieldPath := c3JoinPath(path, key)
	if !allowEmpty && len(arr) == 0 {
		return nil, newC3Error(C3ReasonInvalidFormat, fieldPath, "array must not be empty")
	}
	out := make([]string, 0, len(arr))
	for i, elem := range arr {
		s, ok := elem.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return nil, newC3Error(C3ReasonInvalidFormat, fieldPath, "item %d must be non-blank string", i)
		}
		if idPattern && !c3IDPattern.MatchString(s) {
			return nil, newC3Error(C3ReasonInvalidFormat, fieldPath, "item %d invalid identifier %q", i, s)
		}
		out = append(out, s)
	}
	return out, nil
}
