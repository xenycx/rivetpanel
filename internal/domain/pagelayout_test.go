package domain

import "testing"

func TestParsePageLayout(t *testing.T) {
	for _, in := range []string{"", "{}", "null", " {} "} {
		l, err := ParsePageLayout([]byte(in))
		if err != nil || l.JSON() != "{}" {
			t.Fatalf("%q: %v %s", in, err, l.JSON())
		}
	}
	l, err := ParsePageLayout([]byte(`{"palette":"ember","group_order":[" Economy ","Economy",""],"widgets":{"a":{},"b":{"title":" Cash "}},
		"links":[{"label":"Invite","url":"https://discord.com/x"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParsePageLayout([]byte(`{"widgets":{"Top Chatters":{"hidden":true}}}`)); err != nil {
		t.Fatalf("bot keys with capitals and spaces: %v", err)
	}
	if len(l.GroupOrder) != 1 || l.GroupOrder[0] != "Economy" || len(l.Widgets) != 1 || l.Widgets["b"].Title != "Cash" {
		t.Fatalf("normalized = %+v", l)
	}
	for name, in := range map[string]string{
		"unknown":    `{"x":1}`,
		"palette":    `{"palette":"neon"}`,
		"link":       `{"links":[{"label":"x","url":"ftp://a"}]}`,
		"no label":   `{"links":[{"label":"","url":"https://a.b"}]}`,
		"too many":   `{"hero_widgets":["a","b","c","d","e"]}`,
		"bad key":    `{"widgets":{"bad/key":{"hidden":true}}}`,
		"span":       `{"widgets":{"a":{"span":9}}}`,
		"style":      `{"widgets":{"a":{"style":"pie"}}}`,
		"html title": `{"section_title":"<b>"}`,
		"newline":    `{"section_subtitle":"a\nb"}`,
	} {
		if _, err := ParsePageLayout([]byte(in)); err == nil {
			t.Fatalf("%s: accepted %s", name, in)
		}
	}
}
