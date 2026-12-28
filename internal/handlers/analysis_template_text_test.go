package handlers

import (
	"slices"
	"strings"
	"testing"
)

// TestEntityIDsInValue_TemplateText verifies which IDs in the literal text of a template are
// listed: those that some rendering shows as a whole, not the parts of a longer ID (#575).
func TestEntityIDsInValue_TemplateText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, value string
		want        []string
	}{
		{"continued in every branch", "light.room_{% if x %}a{% else %}b{% endif %}", nil},
		{"whole ID continued in every branch", "light.kitchen{% if x %}_left{% else %}_right{% endif %}", nil},
		{"continued in elif branches", "light.a{% if x %}_1{% elif y %}_2{% else %}_3{% endif %}", nil},
		{"continued after the block", "{% if x %}light.a{% else %}light.b{% endif %}_left", nil},
		{"continued in a nested block", "light.a{% if x %}{% if y %}_1{% else %}_2{% endif %}{% else %}_3{% endif %}", nil},
		{"continued by a rendered value", "light.a{% if x %}{{ y }}{% else %}_b{% endif %}", nil},
		{"continued after a comment", "light.a{# note #}_b", []string{"light.a_b"}},
		{"trailing underscore", "light.room_{% for r in rooms %}{{ r }}{% endfor %}", nil},
		{"text before the ID", "{% if x %}my_{% else %}your_{% endif %}light.a", nil},
		{"whitespace control joins", "light.a {%- if x -%} _1 {%- else -%} _2 {%- endif %}", nil},
		{"optional suffix", "light.a{% if x %}_left{% endif %}", []string{"light.a"}},
		{"suffix in one branch", "light.a{% if x %}_left{% else %}{% endif %}", []string{"light.a"}},
		{"alternatives", "{% if x %}light.a{% elif y %}light.b{% else %}light.c{% endif %}", []string{"light.a", "light.b", "light.c"}},
		{"alternatives with whitespace control", "{%- if x -%}\n  light.a\n{%- else -%}\n  light.b\n{%- endif -%}", []string{"light.a", "light.b"}},
		{"alternatives on lines", "{% if x %}\n  light.a\n{% else %}\n  light.b\n{% endif %}", []string{"light.a", "light.b"}},
		{"optional list item", "light.a{% if x %},light.b{% endif %}, light.c", []string{"light.a", "light.b", "light.c"}},
		{"loop", "{% for r in rooms %}light.a,{% endfor %}light.b", []string{"light.a", "light.b"}},
		{"rendered separator in a loop", "{% for r in l %}{% if r %}light.a{% endif %}{{ ',' if not loop.last }}{% endfor %}", []string{"light.a"}},
		{"rendered list item after a block", "{% if x %}light.a{% else %}light.b{% endif %}{{ ', light.c' if y }}", []string{"light.a", "light.b"}},
		{"rendered list item before a block", "{{ \"light.b,\" if x }}{% if y %}light.a{% endif %}", []string{"light.a"}},
		{"rendered value with plain arguments", "light.a{% if x %}{{ f('b', 'c') }}{% else %}_b{% endif %}", nil},
		{"rendered separator after a value", "light.a{% if x %}{% endif %}{{ ', ' ~ y }}", []string{"light.a"}},
		{"rendered value ending in a separator", "{{ y ~ ', ' }}{% if x %}{% endif %}light.a", []string{"light.a"}},
		{"rendered separator in else", "light.a{{ ', light.b' if x else ', light.c' }}", []string{"light.a"}},
		{"separator as filter argument", "light.room{{ n | replace(' ', '') }}", nil},
		{"separator as method argument", "light.room{{ trigger.id.split(' ')[1] }}", nil},
		{"separator as join argument", "light.room{{ parts | join(',') }}", nil},
		{"separator that joins", "light.room{{ ', '.join(parts) }}", nil},
		{"separator in a comparison", "{{ 'a' if x == ' ' }}light.room", nil},
		{"quoted alternatives", "[\"{% if x %}light.a{% else %}light.b{% endif %}\"]", []string{"light.a", "light.b"}},
		{"alternatives in JSON", "{\"entity\": \"{% if x %}light.a{% else %}light.b{% endif %}\"}", []string{"light.a", "light.b"}},
		{"continued by other word characters", "light.a{% if x %}-b{% else %}B{% endif %}", nil},
		{"separator from iif", "light.a{{ iif(is_state('sun.sun', 'x'), ', light.b', '') }}", []string{"sun.sun", "light.a"}},
		{"separator from the iif filter", "{% if a %}light.a{% endif %}{{ (a and b) | iif(', ', '') }}{% if b %}light.b{% endif %}", []string{"light.a", "light.b"}},
		{"separator in the condition of iif", "light.room{{ iif(x == ' ', '_a', '_b') }}", nil},
		{"separator in a call inside iif", "light.room{{ iif(x, n | replace('a', ' '), '_b') }}", nil},
		{"path with alternatives", "/local/{% if x %}day.png{% else %}night.png{% endif %}", nil},
		{"URL with alternatives", "https://{% if x %}homeassistant.local{% else %}example.org{% endif %}:8123/api", nil},
		{"after set", "{% set y = 1 %}light.a", []string{"light.a"}},
		{"set block", "{% set y %}light.a{% endset %}{{ y }}", []string{"light.a"}},
		{"unbalanced tags", "{% endif %}light.a{% else %}{% if x %}", []string{"light.a"}},
		{"many empty blocks", "light.a" + strings.Repeat("{% if x %}{% endif %}", 200) + "_b", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := entityIDsInValue(tt.value); !slices.Equal(got, tt.want) {
				t.Errorf("entityIDsInValue(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}
