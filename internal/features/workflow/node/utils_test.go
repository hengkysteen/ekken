package node

import (
	"fmt"
	"os"
	"testing"
)

func TestParseTemplate(t *testing.T) {
	variables := map[string]interface{}{
		"API_KEY":  "secret_123",
		"count":    10,
		"incoming": map[string]any{"chat_id": float64(-1000000000042)},
	}

	tests := []struct {
		name     string
		template string
		want     string
	}{
		{
			name:     "large integral JSON number",
			template: "{{ incoming.chat_id }}",
			want:     "-1000000000042",
		},
		{
			name:     "no space",
			template: "Bearer {{API_KEY}}",
			want:     "Bearer secret_123",
		},
		{
			name:     "with spaces",
			template: "Bearer {{ API_KEY }}",
			want:     "Bearer secret_123",
		},
		{
			name:     "multiple spaces",
			template: "Bearer {{   API_KEY   }}",
			want:     "Bearer secret_123",
		},
		{
			name:     "multiple variables",
			template: "{{ API_KEY }} - {{ count }}",
			want:     "secret_123 - 10",
		},
		{
			name:     "arithmetic with spaces",
			template: "Value: {{ count + 5 }}",
			want:     "Value: 15",
		},
		{
			name:     "credential resolution",
			template: "Key: {{ cred.MISTRAL_API_KEY }}",
			want:     "Key: mistral_secret_key",
		},
		{
			name:     "credential resolution no prefix (fail)",
			template: "Key: {{ MISTRAL_API_KEY }}",
			want:     "Key: {{ MISTRAL_API_KEY }}",
		},
	}

	// Mock CredentialResolver
	oldResolver := CredentialResolver
	CredentialResolver = func(key string) (string, error) {
		if key == "cred.MISTRAL_API_KEY" {
			return "mistral_secret_key", nil
		}
		return "", fmt.Errorf("not found")
	}
	defer func() { CredentialResolver = oldResolver }()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseTemplate(tt.template, variables); got != tt.want {
				t.Errorf("ParseTemplate() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseTemplate_Env(t *testing.T) {
	os.Setenv("TEST_VAR", "env_value")
	defer os.Unsetenv("TEST_VAR")

	tests := []struct {
		name     string
		template string
		want     string
	}{
		{
			name:     "env no space",
			template: "{{env.TEST_VAR}}",
			want:     "env_value",
		},
		{
			name:     "env with spaces",
			template: "{{ env.TEST_VAR }}",
			want:     "env_value",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseTemplate(tt.template, nil); got != tt.want {
				t.Errorf("ParseTemplate() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseTemplate_PathResolution(t *testing.T) {
	type sampleMsg struct {
		Sender      string `json:"sender"`
		MessageText string `json:"message_text"`
		Timestamp   int64  `json:"timestamp"`
	}

	variables := map[string]interface{}{
		"user": map[string]interface{}{
			"name": "Budi",
			"age":  30,
		},
		"items": []interface{}{
			map[string]interface{}{"a": "first", "n": 1},
			map[string]interface{}{"a": "second", "n": 2},
		},
		"tags": []string{"kopi", "snack"},
		"whatsapp_trigger.on_message_njk9d": &sampleMsg{
			Sender:      "628123456789@s.whatsapp.net",
			MessageText: "halo ada kopi?",
			Timestamp:   1734136630,
		},
		"http.curl_abc": map[string]interface{}{
			"status_code": 200,
			"body": map[string]interface{}{
				"choices": []interface{}{
					map[string]interface{}{
						"message": map[string]interface{}{
							"content": "Halo kak, ada!",
						},
					},
				},
			},
		},
		"json_str": `{"nested":[{"val":"ok"}]}`,
	}

	tests := []struct {
		name     string
		template string
		want     string
	}{
		{
			name:     "dot notation map",
			template: "Hi {{user.name}} ({{user.age}})",
			want:     "Hi Budi (30)",
		},
		{
			name:     "bracket index on string slice",
			template: "Tag: {{tags[0]}}, {{ tags[1] }}",
			want:     "Tag: kopi, snack",
		},
		{
			name:     "dot numeric index then field",
			template: "{{items.0.a}} / {{items.1.a}}",
			want:     "first / second",
		},
		{
			name:     "bracket index then field",
			template: "{{items[0].a}} - {{items[1].n}}",
			want:     "first - 2",
		},
		{
			name:     "dotted variable name with struct json tag",
			template: "From {{whatsapp_trigger.on_message_njk9d.sender}}: {{whatsapp_trigger.on_message_njk9d.message_text}}",
			want:     "From 628123456789@s.whatsapp.net: halo ada kopi?",
		},
		{
			name:     "deep nested http response with dot index",
			template: "{{http.curl_abc.body.choices.0.message.content}}",
			want:     "Halo kak, ada!",
		},
		{
			name:     "deep nested http response with bracket index",
			template: "{{http.curl_abc.body.choices[0].message.content}}",
			want:     "Halo kak, ada!",
		},
		{
			name:     "json string traversal",
			template: "{{json_str.nested[0].val}}",
			want:     "ok",
		},
		{
			name:     "invalid trailing dot kept as placeholder",
			template: "{{user.}}",
			want:     "{{user.}}",
		},
		{
			name:     "invalid double dot kept as placeholder",
			template: "{{user..name}}",
			want:     "{{user..name}}",
		},
		{
			name:     "out of range index kept as placeholder",
			template: "{{tags[5]}}",
			want:     "{{tags[5]}}",
		},
		{
			name:     "non-numeric bracket index kept as placeholder",
			template: "{{tags[abc]}}",
			want:     "{{tags[abc]}}",
		},
		{
			name:     "missing field kept as placeholder",
			template: "{{user.unknown}}",
			want:     "{{user.unknown}}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseTemplate(tt.template, variables); got != tt.want {
				t.Errorf("ParseTemplate(%q) = %q, want %q", tt.template, got, tt.want)
			}
		})
	}
}

func TestParseTemplate_DottedMapKeys(t *testing.T) {
	variables := map[string]interface{}{
		"runner.run_1": map[string]interface{}{
			"http.request_1": map[string]interface{}{
				"status": 200,
				"body":   map[string]interface{}{"items": []interface{}{map[string]interface{}{"name": "alpha"}}},
			},
			"plain_var": "hello",
			"a.b":       "short",
			"a.b.c":     "longest",
		},
	}

	tests := []struct {
		name     string
		template string
		want     string
	}{
		{
			name:     "plain key inside object",
			template: "{{ runner.run_1.plain_var }}",
			want:     "hello",
		},
		{
			name:     "dotted key inside object",
			template: "{{ runner.run_1.http.request_1.status }}",
			want:     "200",
		},
		{
			name:     "dotted key followed by nested path and array index",
			template: "{{ runner.run_1.http.request_1.body.items[0].name }}",
			want:     "alpha",
		},
		{
			name:     "longest dotted key prefix wins",
			template: "{{ runner.run_1.a.b.c }}",
			want:     "longest",
		},
		{
			name:     "shorter dotted key still resolves",
			template: "{{ runner.run_1.a.b }}",
			want:     "short",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseTemplate(tt.template, variables); got != tt.want {
				t.Errorf("ParseTemplate(%q) = %q, want %q", tt.template, got, tt.want)
			}
		})
	}
}
