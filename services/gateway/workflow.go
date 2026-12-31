package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type compiledWorkflow struct {
	Definition json.RawMessage
	Hash       string
	Tasks      []workflowTask
}

type workflowDocument struct {
	APIVersion string            `json:"api_version,omitempty"`
	Name       string            `json:"name,omitempty"`
	Version    int               `json:"version,omitempty"`
	InputTypes map[string]string `json:"input_types,omitempty"`
	Tasks      []workflowTask    `json:"tasks"`
}

type workflowTask struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	DependsOn  []string        `json:"depends_on"`
	Input      map[string]any  `json:"input"`
	Output     json.RawMessage `json:"output,omitempty"`
	OutputType string          `json:"output_type,omitempty"`
	Condition  json.RawMessage `json:"condition,omitempty"`
}

var workflowReference = regexp.MustCompile(`^\$\{(?:(?:inputs\.([a-z][a-z0-9_-]{0,63}))|(?:tasks\.([a-z][a-z0-9_-]{0,63})\.output))\}$`)

func compileWorkflow(raw []byte) (compiledWorkflow, error) {
	if len(raw) == 0 || len(raw) > 32<<10 {
		return compiledWorkflow{}, errors.New("workflow definition must be between 1 and 32768 bytes")
	}
	raw = bytes.TrimSpace(raw)
	var value any
	var err error
	if len(raw) > 0 && (raw[0] == '{' || raw[0] == '[') {
		value, err = decodeWorkflowJSON(raw)
	} else {
		value, err = decodeWorkflowYAML(raw)
	}
	if err != nil {
		return compiledWorkflow{}, err
	}
	candidate, err := json.Marshal(value)
	if err != nil {
		return compiledWorkflow{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(candidate))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	var document workflowDocument
	if err := decoder.Decode(&document); err != nil {
		return compiledWorkflow{}, err
	}
	if err := validateWorkflow(&document); err != nil {
		return compiledWorkflow{}, err
	}
	definition, err := json.Marshal(document)
	if err != nil {
		return compiledWorkflow{}, err
	}
	return compiledWorkflow{Definition: definition, Hash: fmt.Sprintf("%x", sha256.Sum256(definition)), Tasks: document.Tasks}, nil
}

func validateWorkflow(doc *workflowDocument) error {
	if doc.APIVersion != "" && doc.APIVersion != "agentdock/v1" {
		return errors.New("unsupported workflow api_version")
	}
	if doc.Version < 0 || doc.Version > 2147483647 || len(doc.Name) > 128 {
		return errors.New("invalid workflow version or name")
	}
	if len(doc.Tasks) < 1 || len(doc.Tasks) > 128 {
		return errors.New("workflow requires between 1 and 128 tasks")
	}
	for name, dataType := range doc.InputTypes {
		if !workflowID.MatchString(name) || !workflowTypeValid(dataType) {
			return fmt.Errorf("invalid type declaration for input %q", name)
		}
	}
	tasks := make(map[string]*workflowTask, len(doc.Tasks))
	for index := range doc.Tasks {
		task := &doc.Tasks[index]
		if !workflowID.MatchString(task.ID) || tasks[task.ID] != nil {
			return fmt.Errorf("invalid or duplicate task ID %q", task.ID)
		}
		if task.Type == "" {
			task.Type = "fixture"
		}
		if task.OutputType != "" && !workflowTypeValid(task.OutputType) {
			return fmt.Errorf("task %q has an invalid output type", task.ID)
		}
		if task.DependsOn == nil {
			task.DependsOn = []string{}
		}
		if task.Input == nil {
			task.Input = map[string]any{}
		}
		switch task.Type {
		case "fixture":
		case "research":
			if len(doc.Tasks) != 1 {
				return errors.New("research must be the only task in a workflow")
			}
			if err := validateResearchTask(*task); err != nil {
				return fmt.Errorf("task %q: %w", task.ID, err)
			}
		default:
			return fmt.Errorf("unsupported task type %q", task.Type)
		}
		slices.Sort(task.DependsOn)
		tasks[task.ID] = task
	}

	for _, task := range doc.Tasks {
		for index, dependency := range task.DependsOn {
			if tasks[dependency] == nil || index > 0 && task.DependsOn[index-1] == dependency {
				return fmt.Errorf("task %q has missing or repeated dependency %q", task.ID, dependency)
			}
		}
	}
	if err := validateAcyclic(tasks); err != nil {
		return err
	}
	for _, task := range doc.Tasks {
		if err := validateTaskValues(task, doc.InputTypes, tasks); err != nil {
			return fmt.Errorf("task %q: %w", task.ID, err)
		}
	}
	slices.SortFunc(doc.Tasks, func(left, right workflowTask) int { return strings.Compare(left.ID, right.ID) })
	return nil
}

func validateResearchTask(task workflowTask) error {
	if len(task.DependsOn) != 0 || task.Condition != nil || task.Output != nil || task.OutputType != "" {
		return errors.New("research does not support dependencies, conditions, or declared outputs")
	}
	for key := range task.Input {
		switch key {
		case "query", "limit", "context_lines":
		default:
			return fmt.Errorf("unsupported research input %q", key)
		}
	}
	query, ok := task.Input["query"].(string)
	if !ok || utf8.RuneCountInString(query) > 1000 || strings.ContainsRune(query, 0) || strings.Contains(query, "${") ||
		strings.IndexFunc(query, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) < 0 {
		return errors.New("research query must be searchable literal text of at most 1000 characters")
	}
	for _, bound := range []struct {
		key      string
		min, max int64
	}{
		{"limit", 1, 20},
		{"context_lines", 0, 3},
	} {
		value, exists := task.Input[bound.key]
		if !exists {
			continue
		}
		number, ok := value.(json.Number)
		integer, err := number.Int64()
		if !ok || err != nil || integer < bound.min || integer > bound.max {
			return fmt.Errorf("research %s must be an integer between %d and %d", bound.key, bound.min, bound.max)
		}
	}
	return nil
}

func validateAcyclic(tasks map[string]*workflowTask) error {
	visited := make(map[string]bool, len(tasks))
	visiting := make(map[string]bool, len(tasks))
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("dependency cycle includes task %q", id)
		}
		if visited[id] {
			return nil
		}
		visiting[id] = true
		for _, dependency := range tasks[id].DependsOn {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		delete(visiting, id)
		visited[id] = true
		return nil
	}
	for id := range tasks {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

func validateTaskValues(task workflowTask, inputs map[string]string, tasks map[string]*workflowTask) error {
	refType := func(reference string) (string, error) {
		parts := workflowReference.FindStringSubmatch(reference)
		if parts == nil {
			return "", fmt.Errorf("unsupported reference %q", reference)
		}
		if parts[1] != "" {
			dataType, ok := inputs[parts[1]]
			if !ok {
				return "", fmt.Errorf("input %q is not declared", parts[1])
			}
			return dataType, nil
		}
		if !slices.Contains(task.DependsOn, parts[2]) {
			return "", fmt.Errorf("task %q is not a direct dependency", parts[2])
		}
		dependency := tasks[parts[2]]
		if dependency.OutputType != "" {
			return dependency.OutputType, nil
		}
		if dependency.Output == nil {
			return "object", nil
		}
		output, err := decodeWorkflowJSON(dependency.Output)
		if err != nil {
			return "", err
		}
		if text, ok := output.(string); ok && strings.Contains(text, "${") {
			return "", nil
		}
		return workflowValueType(output), nil
	}
	var validateRefs func(any) error
	validateRefs = func(value any) error {
		switch items := value.(type) {
		case string:
			if strings.Contains(items, "${") {
				_, err := refType(items)
				return err
			}
		case map[string]any:
			for _, child := range items {
				if err := validateRefs(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range items {
				if err := validateRefs(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := validateRefs(task.Input); err != nil {
		return err
	}
	outputType := "object"
	if task.Output != nil {
		value, err := decodeWorkflowJSON(task.Output)
		if err != nil {
			return err
		}
		if err := validateRefs(value); err != nil {
			return err
		}
		outputType = workflowValueType(value)
		if text, ok := value.(string); ok && strings.Contains(text, "${") {
			outputType, err = refType(text)
			if err != nil {
				return err
			}
		}
	}
	if task.OutputType != "" && task.OutputType != outputType && !(task.OutputType == "number" && outputType == "integer") {
		return errors.New("fixture output does not match output_type")
	}
	if task.Condition == nil {
		return nil
	}
	condition, err := decodeWorkflowJSON(task.Condition)
	if err != nil {
		return err
	}
	switch value := condition.(type) {
	case bool:
		return nil
	case string:
		if dataType, err := refType(value); err == nil && dataType == "boolean" {
			return nil
		}
	}
	return errors.New("condition must be a boolean or a whole boolean reference")
}

func workflowTypeValid(value string) bool {
	switch value {
	case "string", "number", "integer", "boolean", "object", "array", "null":
		return true
	default:
		return false
	}
}

func workflowValueType(value any) string {
	switch value := value.(type) {
	case string:
		return "string"
	case json.Number:
		if workflowInteger(string(value)) {
			return "integer"
		}
		return "number"
	case bool:
		return "boolean"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	default:
		return "null"
	}
}

func workflowInteger(number string) bool {
	mantissa, exponent, hasExponent := strings.Cut(strings.ToLower(number), "e")
	power := 0
	if hasExponent {
		var err error
		power, err = strconv.Atoi(exponent)
		if err != nil {
			return false
		}
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimPrefix(whole+fraction, "-")
	significant := strings.TrimRight(digits, "0")
	return significant == "" || power >= len(fraction)-len(digits)+len(significant)
}

func decodeWorkflowJSON(raw []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	value, err := workflowJSONValue(decoder, 0)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("expected one JSON value")
	}
	return value, nil
}

func workflowJSONValue(decoder *json.Decoder, depth int) (any, error) {
	if depth > 32 {
		return nil, errors.New("workflow nesting exceeds 32 levels")
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		value := map[string]any{}
		for decoder.More() {
			token, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := token.(string)
			if !ok {
				return nil, errors.New("invalid JSON object key")
			}
			if _, exists := value[key]; exists {
				return nil, fmt.Errorf("duplicate object key %q", key)
			}
			value[key], err = workflowJSONValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
		}
		_, err = decoder.Token()
		return value, err
	case json.Delim('['):
		value := []any{}
		for decoder.More() {
			child, err := workflowJSONValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			value = append(value, child)
		}
		_, err = decoder.Token()
		return value, err
	case json.Delim('}'), json.Delim(']'):
		return nil, errors.New("unexpected JSON delimiter")
	default:
		return token, nil
	}
}

type workflowYAMLLine struct {
	indent int
	text   string
	number int
}

// The workflow YAML format accepts block maps and lists, JSON flow values,
// and scalar strings, booleans, numbers and null. It has no YAML aliases.
func decodeWorkflowYAML(raw []byte) (any, error) {
	var lines []workflowYAMLLine
	for index, row := range strings.Split(string(raw), "\n") {
		text := strings.TrimLeft(row, " ")
		indent := len(row) - len(text)
		text = stripWorkflowYAMLComment(strings.TrimSpace(text))
		if text == "" {
			continue
		}
		if strings.HasPrefix(strings.TrimLeft(row, " "), "\t") {
			return nil, fmt.Errorf("YAML line %d: tabs are not allowed for indentation", index+1)
		}
		if text == "---" && len(lines) == 0 && indent == 0 {
			continue
		}
		line := workflowYAMLLine{indent: indent, text: text, number: index + 1}
		if strings.HasPrefix(text, "- ") {
			line.text = "-"
			lines = append(lines, line)
			line.indent += len(text[1:]) - len(strings.TrimLeft(text[1:], " ")) + 1
			line.text = strings.TrimLeft(text[1:], " ")
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 || lines[0].indent != 0 {
		return nil, errors.New("expected a top-level YAML block")
	}
	value, remaining, err := workflowYAMLBlock(lines, 0)
	if err != nil {
		return nil, err
	}
	if len(remaining) != 0 {
		return nil, fmt.Errorf("YAML line %d: inconsistent indentation", remaining[0].number)
	}
	return value, nil
}

func stripWorkflowYAMLComment(value string) string {
	var quote byte
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\':
			if quote == '"' {
				i++
			}
		case '\'', '"':
			if quote == value[i] {
				quote = 0
			} else if quote == 0 {
				quote = value[i]
			}
		case '#':
			if quote == 0 && (i == 0 || value[i-1] == ' ' || value[i-1] == '\t') {
				return strings.TrimSpace(value[:i])
			}
		}
	}
	return value
}

func workflowYAMLBlock(lines []workflowYAMLLine, depth int) (any, []workflowYAMLLine, error) {
	first := lines[0]
	if depth > 32 {
		return nil, nil, errors.New("workflow nesting exceeds 32 levels")
	}
	if first.text == "-" {
		var value []any
		for len(lines) > 0 && lines[0].indent == first.indent && lines[0].text == "-" {
			if len(lines) == 1 || lines[1].indent <= first.indent {
				return nil, nil, fmt.Errorf("YAML line %d: list entry requires a value", lines[0].number)
			}
			child, remaining, err := workflowYAMLBlock(lines[1:], depth+1)
			if err != nil {
				return nil, nil, err
			}
			value = append(value, child)
			lines = remaining
		}
		return value, lines, nil
	}
	if _, _, ok := workflowYAMLPair(first.text); !ok {
		value, err := workflowYAMLScalar(first.text)
		return value, lines[1:], err
	}

	value := map[string]any{}
	for len(lines) > 0 && lines[0].indent == first.indent {
		line := lines[0]
		key, scalar, ok := workflowYAMLPair(line.text)
		if !ok {
			return nil, nil, fmt.Errorf("YAML line %d: expected a mapping entry", line.number)
		}
		if _, exists := value[key]; exists {
			return nil, nil, fmt.Errorf("YAML line %d: duplicate key %q", line.number, key)
		}
		lines = lines[1:]
		var child any
		var err error
		if scalar == "" && len(lines) > 0 && lines[0].indent > first.indent {
			child, lines, err = workflowYAMLBlock(lines, depth+1)
		} else {
			child, err = workflowYAMLScalar(scalar)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("YAML line %d: %w", line.number, err)
		}
		value[key] = child
	}
	return value, lines, nil
}

func workflowYAMLPair(value string) (string, string, bool) {
	key, remainder, ok := strings.Cut(value, ":")
	if !ok || remainder != "" && remainder[0] != ' ' {
		return "", "", false
	}
	if !workflowID.MatchString(key) {
		return "", "", false
	}
	return key, strings.TrimSpace(remainder), true
}

func workflowYAMLScalar(text string) (any, error) {
	if text == "" || text == "~" {
		return nil, nil
	}
	if value, err := decodeWorkflowJSON([]byte(text)); err == nil {
		return value, nil
	}
	switch text[0] {
	case '\'':
		if len(text) >= 2 && text[len(text)-1] == '\'' {
			value := text[1 : len(text)-1]
			if !strings.Contains(strings.ReplaceAll(value, "''", ""), "'") {
				return strings.ReplaceAll(value, "''", "'"), nil
			}
		}
	case '[':
		if strings.HasSuffix(text, "]") {
			var values []any
			for _, item := range strings.Split(text[1:len(text)-1], ",") {
				item := strings.TrimSpace(item)
				if !workflowID.MatchString(item) {
					return nil, errors.New("flow list must be JSON or a list of identifiers")
				}
				values = append(values, item)
			}
			return values, nil
		}
	case '&', '*', '!', '|', '>', '{', '"', '%', '@', '`':
		// Reject constructs that could be interpreted differently by a full YAML parser.
	default:
		if !strings.Contains(text, ": ") && text != "---" && text != "..." {
			return text, nil
		}
	}
	return nil, fmt.Errorf("unsupported YAML scalar %q", text)
}
