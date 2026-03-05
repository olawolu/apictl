package openapi

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

var pathParamPattern = regexp.MustCompile(`\{([^{}]+)\}`)

// Plan is an executable request plan generated from an OpenAPI document.
type Plan struct {
	BaseURL  string
	Steps    []Step
	Warnings []string
}

// Step is a generated HTTP request from a single OpenAPI operation.
type Step struct {
	Name     string
	Method   string
	Path     string
	Query    map[string]string
	Headers  map[string]string
	Body     []byte
	Expected ResponseExpectation
}

// ResponseExpectation describes acceptable HTTP response codes.
type ResponseExpectation struct {
	Any     bool
	Codes   map[int]struct{}
	Classes map[int]struct{}
}

// Match returns true when a status code is accepted by the expectation.
func (r ResponseExpectation) Match(statusCode int) bool {
	if r.Any {
		return true
	}
	if _, ok := r.Codes[statusCode]; ok {
		return true
	}
	if _, ok := r.Classes[statusCode/100]; ok {
		return true
	}
	return false
}

// String returns a human-readable representation of expected statuses.
func (r ResponseExpectation) String() string {
	if r.Any {
		return "any"
	}

	parts := make([]string, 0, len(r.Codes)+len(r.Classes))
	for class := range r.Classes {
		parts = append(parts, fmt.Sprintf("%dXX", class))
	}
	codes := make([]int, 0, len(r.Codes))
	for code := range r.Codes {
		codes = append(codes, code)
	}
	sort.Ints(codes)
	for _, code := range codes {
		parts = append(parts, strconv.Itoa(code))
	}
	if len(parts) == 0 {
		return "2XX"
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

// LoadPlan reads an OpenAPI YAML/JSON document and generates executable request steps.
func LoadPlan(specPath, baseURL string) (*Plan, error) {
	if strings.TrimSpace(baseURL) == "" {
		return nil, fmt.Errorf("base URL is required")
	}

	data, err := os.ReadFile(specPath)
	if err != nil {
		return nil, fmt.Errorf("read OpenAPI spec %q: %w", specPath, err)
	}

	var doc document
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse OpenAPI spec %q: %w", specPath, err)
	}
	if len(doc.Paths) == 0 {
		return nil, fmt.Errorf("OpenAPI spec has no paths")
	}

	plan := &Plan{BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/")}

	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	for _, p := range paths {
		item := doc.Paths[p]
		pathParams := parametersToIndex(item.Parameters)

		for _, method := range orderedMethods() {
			op := item.operationByMethod(method)
			if op == nil {
				continue
			}
			if op.Ref != "" {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("skipping %s %s: operation $ref is not supported", strings.ToUpper(method), p))
				continue
			}

			opParams := cloneParameterIndex(pathParams)
			mergeParameterIndex(opParams, parametersToIndex(op.Parameters))

			step := Step{
				Method:   strings.ToUpper(method),
				Path:     resolvePath(p, opParams),
				Query:    map[string]string{},
				Headers:  map[string]string{},
				Expected: buildResponseExpectation(op.Responses),
			}

			step.Name = buildStepName(step.Method, p, op)

			for _, param := range opParams {
				if param.Ref != "" {
					plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s %s: unresolved parameter ref %q", step.Method, p, param.Ref))
					continue
				}

				value := sampleValueFromParameter(param)
				if value == "" {
					continue
				}

				switch strings.ToLower(param.In) {
				case "query":
					if param.Required || hasDefaultOrExample(param) {
						step.Query[param.Name] = value
					}
				case "header":
					if param.Required || hasDefaultOrExample(param) {
						step.Headers[param.Name] = value
					}
				}
			}

			body, contentType, bodyErr := buildRequestBody(op.RequestBody)
			if bodyErr != nil {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s %s: %v", step.Method, p, bodyErr))
			}
			if len(body) > 0 {
				step.Body = body
				if contentType != "" {
					step.Headers["Content-Type"] = contentType
				}
			}

			plan.Steps = append(plan.Steps, step)
		}
	}

	if len(plan.Steps) == 0 {
		return nil, fmt.Errorf("no executable operations found in OpenAPI spec")
	}

	return plan, nil
}

func orderedMethods() []string {
	return []string{"get", "post", "put", "patch", "delete", "head", "options"}
}

func buildStepName(method, path string, op *operation) string {
	if strings.TrimSpace(op.OperationID) != "" {
		return op.OperationID
	}
	if strings.TrimSpace(op.Summary) != "" {
		return strings.TrimSpace(op.Summary)
	}
	return method + " " + path
}

func parametersToIndex(params []parameter) map[string]parameter {
	indexed := map[string]parameter{}
	for _, param := range params {
		if param.Ref != "" {
			indexed[param.Ref] = param
			continue
		}
		key := strings.ToLower(strings.TrimSpace(param.In)) + ":" + strings.TrimSpace(param.Name)
		indexed[key] = param
	}
	return indexed
}

func cloneParameterIndex(input map[string]parameter) map[string]parameter {
	out := make(map[string]parameter, len(input))
	for k, v := range input {
		out[k] = v
	}
	return out
}

func mergeParameterIndex(dst, src map[string]parameter) {
	for k, v := range src {
		dst[k] = v
	}
}

func resolvePath(rawPath string, params map[string]parameter) string {
	resolved := rawPath
	matches := pathParamPattern.FindAllStringSubmatch(rawPath, -1)
	for _, match := range matches {
		if len(match) != 2 {
			continue
		}
		name := match[1]
		key := "path:" + name
		value := "sample"
		if param, ok := params[key]; ok {
			if sampled := sampleValueFromParameter(param); sampled != "" {
				value = sampled
			}
		}
		resolved = strings.ReplaceAll(resolved, "{"+name+"}", value)
	}
	return resolved
}

func hasDefaultOrExample(param parameter) bool {
	if param.Example != nil {
		return true
	}
	if param.Schema == nil {
		return false
	}
	return param.Schema.Example != nil || param.Schema.Default != nil || len(param.Schema.Enum) > 0
}

func sampleValueFromParameter(param parameter) string {
	if param.Example != nil {
		return stringifyScalar(param.Example)
	}
	if param.Schema != nil {
		if param.Schema.Example != nil {
			return stringifyScalar(param.Schema.Example)
		}
		if param.Schema.Default != nil {
			return stringifyScalar(param.Schema.Default)
		}
		if len(param.Schema.Enum) > 0 {
			return stringifyScalar(param.Schema.Enum[0])
		}
		switch strings.ToLower(param.Schema.Type) {
		case "integer", "number":
			return "1"
		case "boolean":
			return "true"
		case "string":
			if strings.EqualFold(param.Schema.Format, "uuid") {
				return "00000000-0000-0000-0000-000000000001"
			}
			return "sample"
		case "array":
			return "sample"
		case "object":
			return "sample"
		}
	}
	return "sample"
}

func buildRequestBody(body *requestBody) ([]byte, string, error) {
	if body == nil {
		return nil, "", nil
	}
	if body.Ref != "" {
		return nil, "", fmt.Errorf("requestBody $ref %q is not supported", body.Ref)
	}
	if len(body.Content) == 0 {
		if body.Required {
			return []byte("{}"), "application/json", nil
		}
		return nil, "", nil
	}

	contentType := chooseContentType(body.Content)
	media := body.Content[contentType]

	if len(media.Examples) > 0 {
		keys := make([]string, 0, len(media.Examples))
		for k := range media.Examples {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		chosen := media.Examples[keys[0]]
		if chosen.Value != nil {
			payload, err := marshalBodyValue(chosen.Value, contentType)
			if err != nil {
				return nil, "", err
			}
			return payload, contentType, nil
		}
	}

	if media.Example != nil {
		payload, err := marshalBodyValue(media.Example, contentType)
		if err != nil {
			return nil, "", err
		}
		return payload, contentType, nil
	}

	if media.Schema != nil {
		if media.Schema.Example != nil {
			payload, err := marshalBodyValue(media.Schema.Example, contentType)
			if err != nil {
				return nil, "", err
			}
			return payload, contentType, nil
		}
		if media.Schema.Default != nil {
			payload, err := marshalBodyValue(media.Schema.Default, contentType)
			if err != nil {
				return nil, "", err
			}
			return payload, contentType, nil
		}
		if len(media.Schema.Enum) > 0 {
			payload, err := marshalBodyValue(media.Schema.Enum[0], contentType)
			if err != nil {
				return nil, "", err
			}
			return payload, contentType, nil
		}

		switch strings.ToLower(media.Schema.Type) {
		case "object":
			return []byte("{}"), contentType, nil
		case "array":
			return []byte("[]"), contentType, nil
		case "boolean":
			return []byte("true"), contentType, nil
		case "integer", "number":
			return []byte("1"), contentType, nil
		case "string":
			if strings.Contains(strings.ToLower(contentType), "json") {
				return []byte(`"sample"`), contentType, nil
			}
			return []byte("sample"), contentType, nil
		}
	}

	if body.Required {
		if strings.Contains(strings.ToLower(contentType), "json") {
			return []byte("{}"), contentType, nil
		}
		return []byte("sample"), contentType, nil
	}

	return nil, "", nil
}

func chooseContentType(content map[string]mediaType) string {
	if _, ok := content["application/json"]; ok {
		return "application/json"
	}
	keys := make([]string, 0, len(content))
	for k := range content {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys[0]
}

func marshalBodyValue(value any, contentType string) ([]byte, error) {
	if strings.Contains(strings.ToLower(contentType), "json") {
		payload, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("marshal JSON request body: %w", err)
		}
		return payload, nil
	}

	scalar := stringifyScalar(value)
	if scalar == "" {
		payload, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("marshal request body: %w", err)
		}
		return payload, nil
	}
	return []byte(scalar), nil
}

func stringifyScalar(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	case int8:
		return strconv.FormatInt(int64(v), 10)
	case int16:
		return strconv.FormatInt(int64(v), 10)
	case int32:
		return strconv.FormatInt(int64(v), 10)
	case int64:
		return strconv.FormatInt(v, 10)
	case uint:
		return strconv.FormatUint(uint64(v), 10)
	case uint8:
		return strconv.FormatUint(uint64(v), 10)
	case uint16:
		return strconv.FormatUint(uint64(v), 10)
	case uint32:
		return strconv.FormatUint(uint64(v), 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		return ""
	}
}

func buildResponseExpectation(responses map[string]response) ResponseExpectation {
	expectation := ResponseExpectation{
		Codes:   map[int]struct{}{},
		Classes: map[int]struct{}{},
	}

	for key := range responses {
		normalized := strings.TrimSpace(strings.ToUpper(key))
		switch {
		case normalized == "DEFAULT":
			expectation.Any = true
		case len(normalized) == 3 && strings.HasSuffix(normalized, "XX"):
			class, err := strconv.Atoi(string(normalized[0]))
			if err == nil {
				expectation.Classes[class] = struct{}{}
			}
		default:
			code, err := strconv.Atoi(normalized)
			if err == nil {
				expectation.Codes[code] = struct{}{}
			}
		}
	}

	if !expectation.Any && len(expectation.Codes) == 0 && len(expectation.Classes) == 0 {
		expectation.Classes[2] = struct{}{}
	}

	return expectation
}

type document struct {
	Paths map[string]pathItem `yaml:"paths"`
}

type pathItem struct {
	Parameters []parameter `yaml:"parameters"`
	Get        *operation  `yaml:"get"`
	Post       *operation  `yaml:"post"`
	Put        *operation  `yaml:"put"`
	Patch      *operation  `yaml:"patch"`
	Delete     *operation  `yaml:"delete"`
	Head       *operation  `yaml:"head"`
	Options    *operation  `yaml:"options"`
}

func (p pathItem) operationByMethod(method string) *operation {
	switch method {
	case "get":
		return p.Get
	case "post":
		return p.Post
	case "put":
		return p.Put
	case "patch":
		return p.Patch
	case "delete":
		return p.Delete
	case "head":
		return p.Head
	case "options":
		return p.Options
	default:
		return nil
	}
}

type operation struct {
	Ref         string              `yaml:"$ref"`
	OperationID string              `yaml:"operationId"`
	Summary     string              `yaml:"summary"`
	Parameters  []parameter         `yaml:"parameters"`
	RequestBody *requestBody        `yaml:"requestBody"`
	Responses   map[string]response `yaml:"responses"`
}

type parameter struct {
	Ref      string  `yaml:"$ref"`
	Name     string  `yaml:"name"`
	In       string  `yaml:"in"`
	Required bool    `yaml:"required"`
	Example  any     `yaml:"example"`
	Schema   *schema `yaml:"schema"`
}

type requestBody struct {
	Ref      string               `yaml:"$ref"`
	Required bool                 `yaml:"required"`
	Content  map[string]mediaType `yaml:"content"`
}

type mediaType struct {
	Example  any                `yaml:"example"`
	Examples map[string]example `yaml:"examples"`
	Schema   *schema            `yaml:"schema"`
}

type example struct {
	Value any `yaml:"value"`
}

type schema struct {
	Type    string `yaml:"type"`
	Format  string `yaml:"format"`
	Example any    `yaml:"example"`
	Default any    `yaml:"default"`
	Enum    []any  `yaml:"enum"`
}

type response struct{}
