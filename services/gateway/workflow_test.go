package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCompileWorkflowCanonicalHash(t *testing.T) {
	a := []byte(`{"input_types":{"enabled":"boolean"},"tasks":[{"id":"build","type":"fixture","output":true},{"id":"join","type":"fixture","depends_on":["build"],"condition":"${inputs.enabled}","input":{"artifact":"${tasks.build.output}"}}]}`)
	b := []byte(`{"tasks":[{"type":"fixture","id":"build","output":true,"depends_on":[],"input":{}},{"depends_on":["build"],"input":{"artifact":"${tasks.build.output}"},"id":"join","condition":"${inputs.enabled}","type":"fixture"}],"input_types":{"enabled":"boolean"}}`)
	first, err := compileWorkflow(a)
	if err != nil {
		t.Fatal(err)
	}
	second, err := compileWorkflow(b)
	if err != nil {
		t.Fatal(err)
	}
	if first.Hash == "" || first.Hash != second.Hash || len(first.Tasks) != 2 {
		t.Fatalf("normalization differs: %s vs %s", first.Definition, second.Definition)
	}
	var canonical map[string]json.RawMessage
	if err := json.Unmarshal(first.Definition, &canonical); err != nil || len(canonical["tasks"]) == 0 {
		t.Fatalf("missing task list: %s, %v", first.Definition, err)
	}
}

func TestCompileRejectsInvalidGraphsAndReferences(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{"cycle", `{"tasks":[{"id":"a","type":"fixture","depends_on":["b"]},{"id":"b","type":"fixture","depends_on":["a"]}]}`},
		{"missing dependency", `{"tasks":[{"id":"a","type":"fixture","depends_on":["b"]}]}`},
		{"duplicate dependency", `{"tasks":[{"id":"a","type":"fixture"},{"id":"b","type":"fixture","depends_on":["a","a"]}]}`},
		{"duplicate task", `{"tasks":[{"id":"a","type":"fixture"},{"id":"a","type":"fixture"}]}`},
		{"unknown condition input", `{"tasks":[{"id":"a","type":"fixture","condition":"${inputs.enabled}"}]}`},
		{"nonboolean condition", `{"input_types":{"enabled":"string"},"tasks":[{"id":"a","type":"fixture","condition":"${inputs.enabled}"}]}`},
		{"expression", `{"tasks":[{"id":"a","type":"fixture","condition":"true || false"}]}`},
		{"null condition", `{"tasks":[{"id":"a","type":"fixture","condition":null}]}`},
		{"output without direct dependency", `{"tasks":[{"id":"a","type":"fixture","output":2},{"id":"b","type":"fixture","input":{"count":"${tasks.a.output}"}}]}`},
		{"interpolation", `{"input_types":{"label":"string"},"tasks":[{"id":"a","type":"fixture","input":{"label":"prefix ${inputs.label}"}}]}`},
		{"wrong output type", `{"tasks":[{"id":"a","type":"fixture","output":true,"output_type":"string"}]}`},
		{"duplicate keys", `{"tasks":[],"tasks":[{"id":"a","type":"fixture"}]}`},
		{"unsupported task", `{"tasks":[{"id":"a","type":"shell"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := compileWorkflow([]byte(tc.raw)); err == nil {
				t.Fatal("invalid graph accepted")
			}
		})
	}
}

func TestCompileWorkflowYAML(t *testing.T) {
	raw := []byte(`api_version: agentdock/v1
input_types:
  enabled: boolean
tasks:
  - id: build
    type: fixture
    output: true
  - id: join
    type: fixture
    depends_on:
      - build
    condition: '${inputs.enabled}'
    input:
      artifact: '${tasks.build.output}'
`)
	graph, err := compileWorkflow(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(graph.Definition), `"depends_on":["build"]`) {
		t.Fatalf("unexpected graph: %s", graph.Definition)
	}
}

func TestCompileWorkflowChecksNumericOutputType(t *testing.T) {
	for _, tc := range []struct {
		literal string
		valid   bool
	}{
		{"1.0", true},
		{"0.01e3", true},
		{"1.1", false},
		{"1e-2", false},
		{"-0.0", true},
	} {
		_, err := compileWorkflow([]byte(`{"tasks":[{"id":"one","output_type":"integer","output":` + tc.literal + `}]}`))
		if (err == nil) != tc.valid {
			t.Fatalf("output %s: %v", tc.literal, err)
		}
	}
}

func TestCompileResearchWorkflow(t *testing.T) {
	graph, err := compileWorkflow([]byte(`tasks:
  - id: search
    type: research
    input:
      query: "恢复 ²"
      limit: 20
      context_lines: 0
`))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"tasks":[{"id":"search","type":"research","depends_on":[],"input":{"context_lines":0,"limit":20,"query":"恢复 ²"}}]}`
	if string(graph.Definition) != want {
		t.Fatalf("unexpected worker payload: %s", graph.Definition)
	}
}

func TestCompileRejectsUnsupportedResearchTasks(t *testing.T) {
	for _, tc := range []struct {
		name string
		node string
	}{
		{"missing query", `"input":{}`},
		{"blank query", `"input":{"query":" _! "}`},
		{"NUL in query", `"input":{"query":"word\u0000"}`},
		{"long query", `"input":{"query":"` + strings.Repeat("界", 1001) + `"}`},
		{"input reference", `"input":{"query":"${inputs.query}"}`},
		{"source override", `"input":{"query":"word","sources":["private.md"]}`},
		{"capability override", `"input":{"query":"word"},"requirements":["fixture"]`},
		{"noninteger limit", `"input":{"query":"word","limit":1.0}`},
		{"out of range limit", `"input":{"query":"word","limit":21}`},
		{"boolean limit", `"input":{"query":"word","limit":true}`},
		{"negative context lines", `"input":{"query":"word","context_lines":-1}`},
		{"noninteger context lines", `"input":{"query":"word","context_lines":1e0}`},
		{"condition", `"input":{"query":"word"},"condition":true`},
		{"output", `"input":{"query":"word"},"output":null`},
		{"output type", `"input":{"query":"word"},"output_type":"object"`},
		{"dependency", `"input":{"query":"word"},"depends_on":["a"]`},
		{"companion task", `"input":{"query":"word"}},{"id":"b","type":"fixture"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"input_types":{"query":"string"},"tasks":[{"id":"a","type":"research",` + tc.node + `}]}`
			if _, err := compileWorkflow([]byte(raw)); err == nil {
				t.Fatal("invalid research workflow accepted")
			}
		})
	}
}
