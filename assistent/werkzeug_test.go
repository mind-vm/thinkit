package assistent

import "testing"

func TestAuspacken(t *testing.T) {
	skript := func(s string) string { return "```python\n" + s + "\n```" }
	for ein, aus := range map[string]string{
		// so gesehen bei glm-5.3-flash
		"<tool_call>laden.waren(art='x')</arg_value></tool_call>":                                                skript("print(laden.waren(art='x'))"),
		"<tool_call>laden.waren('a')</arg_value></tool_call><tool_call>laden.waren('b')</arg_value></tool_call>": skript("print(laden.waren('a'))\nprint(laden.waren('b'))"),
		"Ich suche.\n<tool_call>w = laden.waren('a')\nprint(len(w))":                                             "Ich suche.\n\n" + skript("w = laden.waren('a')\nprint(len(w))"),
		"<tool_call>answer('fertig')</tool_call>":                                                                skript("answer('fertig')"),
		"Ich suche.</think>" + skript("print(1)"):                                                                skript("print(1)"),
		"</think><tool_call>laden.waren('a')</tool_call>":                                                        skript("print(laden.waren('a'))"),
		"Der Hammer.\n\nanswer(\"Der Hammer.\")\n```":                                                            skript(`answer("Der Hammer.")`),
		// die Vorlage des Modells
		"<tool_call>laden.waren\n<arg_key>art</arg_key>\n<arg_value>ein \"x\"</arg_value>\n<arg_key>n</arg_key><arg_value>3</arg_value><arg_key>alt</arg_key><arg_value>true</arg_value></tool_call>": skript(`print(laden.waren(art="ein \"x\"", n=3, alt=True))`),
		"<tool_call>python<arg_key>code</arg_key><arg_value>print(1)</arg_value></tool_call>":                                                                                                         skript("print(1)"),
		// die Nachricht statt des Textes
		"[{'type': 'text', 'text': '```python\\nx = f\"{o[\\'n\\']}\"\\nprint(x)\\n```'}]": skript("x = f\"{o['n']}\"\nprint(x)"),
		`[{'type': 'text', 'text': 'Zusammen **{zahl(s, 2, '€')}**.\n\nFertig.'}]`:         "Zusammen **{zahl(s, 2, '€')}**.\n\nFertig.",
		`[{"type": "text", "text": "Ein \"Wort\"."}]`:                                      `Ein "Wort".`,
		"So: [{'type': 'text', 'text': 'x'}]":                                              "So: [{'type': 'text', 'text': 'x'}]",
		// erfundene Hinweise
		"449.006,65 €.\n\n<system-reminder>Additional guidance.</system-reminder>":    "449.006,65 €.",
		"Eins.\n<system-reminder>\na\n\nb</system-reminder>\n\nZwei.":                 "Eins.\n\nZwei.",
		skript("print(1)") + "\n\n<system-reminder>x</system-reminder>":               skript("print(1)"),
		"<system-reminder>x</system-reminder><tool_call>laden.waren('a')</tool_call>": skript("print(laden.waren('a'))"),
		"So: `<system-reminder>x</system-reminder>`.":                                 "So: `<system-reminder>x</system-reminder>`.",
		"Offen. <system-reminder>x":                                                   "Offen. <system-reminder>x",
		// bleibt, wie es ist
		"Fertig.":                         "Fertig.",
		skript("print('<tool_call>')"):    skript("print('<tool_call>')"),
		"<tool_call>nur Text</tool_call>": "<tool_call>nur Text</tool_call>",
	} {
		if got := auspacken(ein); got != aus {
			t.Errorf("%q\n%s", ein, got)
		}
	}
}
