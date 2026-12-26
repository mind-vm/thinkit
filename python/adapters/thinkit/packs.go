package thinkit

// Default describes what agentloop.DefaultCapabilities and
// agentloop.DefaultSandboxBuilder install. NewLanguage leaves out what a
// sandbox does not have. The markdown and http modules are not here: they are
// loaded with require(), and http_request takes the place of the second.
var Default = []Func{
	{Name: "fetch", Options: []string{"headers"},
		Signature: "def fetch(url: str, headers: dict[str, str] | None = None) -> dict",
		Doc:       "HTTP GET: {'status': int, 'body': str, 'headers': dict}. Asks the user if the domain is not allowed yet."},
	{Name: "http", Options: []string{"method", "body", "headers"},
		Signature: "def http_request(url: str, method: str, body: str | None = None, headers: dict[str, str] | None = None) -> dict",
		Doc:       "Like fetch, with another method: POST, PUT, PATCH or DELETE."},
	{Name: "allowUrls",
		Signature: "def allow_urls(domains: list[str]) -> bool",
		Doc:       "Ask for several domains at once, before fetching in a loop."},
	{Name: "htmlToMarkdown",
		Signature: "def html_to_markdown(html: str) -> str",
		Doc:       "Make a fetched page readable."},
	{Name: "ai",
		Signature: "def ai(prompt: str, system: str | None = None) -> str",
		Doc:       "Free-text LLM call: summarize, classify, translate."},
	{Name: "aiJSON",
		Signature: "def ai_json(prompt: str, schema: object = None) -> object",
		Doc:       "LLM call that returns parsed JSON. schema is an example value of the shape you want. The result is not validated."},
	{Name: "skillList",
		Signature: "def skill_list() -> list[dict]",
		Doc:       "List the available skills: [{'name': str, 'description': str, 'type': str}]."},
	{Name: "skillGet",
		Signature: "def skill_get(name: str) -> str",
		Doc:       "Read a skill's instructions, before using it."},
}

// Blocks describes ext.BlocksPack: how a script shows results to the user.
// Where the numbers come from and which blocks to prefer is up to the
// application, which says so in its own context.
var Blocks = []Func{
	{Name: "emitMarkdown", Options: []string{"id"},
		Signature: "def emit_markdown(markdown: str, id: str | None = None) -> None",
		Doc:       "Show text to the user. Here and below: emitting again with the same id replaces that block instead of adding another."},
	{Name: "emitTable", Options: []string{"columns", "rows", "title", "id"},
		Signature: "def emit_table(columns: list[str], rows: list[dict], title: str | None = None, id: str | None = None) -> None",
		Doc:       "Show a table. rows are dicts keyed by the column names. Long tables are cut and marked as such."},
	{Name: "emitChart", Options: []string{"variant", "data", "x", "series", "title", "unit", "horizontal", "size", "types", "id"},
		Signature: "def emit_chart(variant: str, data: list[dict], x: str, series: list[str], title: str | None = None, unit: str | None = None, horizontal: bool | None = None, size: str | None = None, types: dict[str, str] | None = None, id: str | None = None) -> None",
		Doc: "Show a chart over rows. variant: 'bar' (compare categories), 'line' or 'area' (trend over time), 'donut' or 'pie' (parts of a whole, one series); " +
			"also composite, radialBar, funnel, radar, scatter, bubble, sparkline, heatmap. x is the category or x-axis column, series the value columns; all must be keys of the rows. " +
			"unit is a short text after the numbers ('EUR', '%'). horizontal is for bar charts with long category names. Aggregate before charting many rows."},
	{Name: "emitStats", Options: []string{"items", "title", "cols", "id"},
		Signature: "def emit_stats(items: list[dict], title: str | None = None, cols: int | None = None, id: str | None = None) -> None",
		Doc: "Show headline figures: [{'label': str, 'value': str, 'unit': str, 'delta': float, 'hint': str}], the last three optional. " +
			"value is the formatted text to show, delta a change as a fraction (0.12 is +12%)."},
}
