package web

import (
	"bytes"
	"html/template"
	"math"

	"graphpulse/src/report"
)

var page = template.Must(template.New("card").Funcs(template.FuncMap{
	"barWidth": barWidth,
}).Parse(pageTemplate))

func barWidth(value float64) float64 {
	if math.IsNaN(value) || value <= 0 {
		return 0
	}
	if value >= 1 || math.IsInf(value, 1) {
		return 100
	}
	return value * 100
}

func Render(card report.Card) ([]byte, error) {
	var buffer bytes.Buffer
	if err := page.Execute(&buffer, card); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

const pageTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>GraphPulse report card {{.Version}}</title>
<style>
:root { color-scheme: light; --ink: #17202a; --muted: #5b6572; --line: #d9dee5; --paper: #f7f9fc; --panel: #ffffff; --good: #1c6b57; --bad: #a3362d; }
* { box-sizing: border-box; }
body { margin: 0; background: var(--paper); color: var(--ink); font: 16px/1.5 system-ui, -apple-system, "Segoe UI", sans-serif; }
main { max-width: 72rem; margin: 0 auto; padding: 2rem 1.25rem 4rem; }
h1, h2 { line-height: 1.2; }
h1 { font-size: clamp(1.75rem, 4vw, 2.5rem); margin: 0.25rem 0; }
h2 { font-size: 1.1rem; margin: 0 0 0.75rem; }
p { margin: 0.35rem 0; }
.eyebrow { color: var(--muted); font-size: 0.8rem; letter-spacing: 0.12em; text-transform: uppercase; }
.sub { color: var(--muted); }
.verdict { display: inline-block; padding: 0.1rem 0.55rem; border-radius: 0.35rem; font-size: 0.8em; vertical-align: middle; }
.verdict.pass { color: #ffffff; background: var(--good); }
.verdict.fail { color: #ffffff; background: var(--bad); }
section { background: var(--panel); border: 1px solid var(--line); border-radius: 0.75rem; margin: 1rem 0; padding: 1.25rem; }
.grid { display: grid; gap: 1rem; grid-template-columns: repeat(auto-fit, minmax(15rem, 1fr)); }
dl { display: grid; gap: 0.35rem 0.75rem; grid-template-columns: auto 1fr; margin: 0; }
dt { color: var(--muted); }
dd { margin: 0; overflow-wrap: anywhere; }
.tablewrap { overflow-x: auto; }
table { border-collapse: collapse; width: 100%; font-variant-numeric: tabular-nums; }
th, td { border-bottom: 1px solid var(--line); padding: 0.55rem 0.6rem; text-align: left; white-space: nowrap; }
th { color: var(--muted); font-size: 0.8rem; font-weight: 600; letter-spacing: 0.03em; text-transform: uppercase; }
.bar { background: var(--paper); border-radius: 0.25rem; display: inline-block; height: 0.55rem; margin-right: 0.4rem; vertical-align: middle; width: 4.5rem; }
.bar span { background: var(--good); border-radius: 0.25rem; display: block; height: 100%; }
.limits ul { margin: 0; padding-left: 1.2rem; }
code { background: var(--paper); border-radius: 0.2rem; padding: 0.05rem 0.25rem; }
@media (max-width: 40rem) { main { padding: 1rem 0.75rem 3rem; } section { padding: 1rem; } dl { grid-template-columns: 1fr; } dd { margin-bottom: 0.35rem; } }
</style>
</head>
<body>
<main>
<header>
<p class="eyebrow">GraphPulse protocol {{.ProtocolVersion}} report card</p>
<h1>Structural drift check: <span class="verdict {{if eq .Verdict "PASS"}}pass{{else}}fail{{end}}">{{.Verdict}}</span></h1>
<p class="sub">Build {{.Version}} · commit {{.CodeCommit}} · input {{.Input.Label}}</p>
</header>
<section class="grid">
<div>
<h2>Input</h2>
<dl>
<dt>SHA-256</dt><dd><code>{{.Input.SHA256}}</code></dd>
<dt>Edges ingested</dt><dd>{{.Input.Edges}}</dd>
<dt>Skipped</dt><dd>{{.Input.Skipped}}</dd>
<dt>Label</dt><dd>{{.Input.Label}}</dd>
</dl>
</div>
<div>
<h2>Memory and window</h2>
<dl>
<dt>Budget edges</dt><dd>{{.Memory.BudgetEdges}}</dd>
<dt>Declared RSS</dt><dd>{{printf "%.1f" .Memory.DeclaredRSSMB}} MB</dd>
<dt>Window index</dt><dd>{{.Window.Index}}</dd>
<dt>Window edges</dt><dd>{{.Window.Edges}}</dd>
<dt>Edge span</dt><dd>{{.Window.StartEdge}} to {{.Window.EndEdge}}</dd>
<dt>Seed</dt><dd>{{.Seed}}</dd>
</dl>
</div>
<div>
<h2>Accuracy</h2>
<dl>
<dt>RHAS NDCC</dt><dd>{{printf "%.6f" .RHAS.NDCC}}</dd>
<dt>RHAS WDCC</dt><dd>{{printf "%.6f" .RHAS.WDCC}}</dd>
<dt>Alert distance</dt><dd>{{printf "%.6f" .Alert.Distance}}</dd>
<dt>Threshold</dt><dd>{{printf "%.6f" .Alert.Threshold}}</dd>
</dl>
</div>
</section>
<section>
<h2>Binned estimates</h2>
<div class="tablewrap"><table>
<thead><tr><th>Band</th><th>NDCC</th><th>NDCC interval</th><th>WDCC</th><th>WDCC interval</th><th>Head</th><th>Tail</th></tr></thead>
<tbody>
{{range .Bins}}<tr>
<td>{{.Lower}}-{{.Upper}}</td>
<td><span class="bar"><span style="width:{{printf "%.2f" (barWidth .NDCC)}}%"></span></span>{{printf "%.4f" .NDCC}}</td>
<td>{{printf "[%.4f, %.4f]" (index .NDCCTri 0) (index .NDCCTri 1)}}</td>
<td><span class="bar"><span style="width:{{printf "%.2f" (barWidth .WDCC)}}%"></span></span>{{printf "%.4f" .WDCC}}</td>
<td>{{printf "[%.4f, %.4f]" (index .WDCCTri 0) (index .WDCCTri 1)}}</td>
<td>{{.HeadNodes}}</td>
<td>{{.TailNodes}}</td>
</tr>{{else}}<tr><td colspan="7">No valid bins.</td></tr>{{end}}
</tbody>
</table></div>
</section>
<section>
<h2>Alert record</h2>
<dl>
<dt>Fired</dt><dd>{{.Alert.Fired}}</dd>
<dt>Window</dt><dd>{{.Alert.Window}}</dd>
<dt>Window edges</dt><dd>{{.Alert.WindowEdges}}</dd>
<dt>Budget edges</dt><dd>{{.Alert.BudgetEdges}}</dd>
<dt>Seed</dt><dd>{{.Alert.Seed}}</dd>
<dt>Distance</dt><dd>{{printf "%.6f" .Alert.Distance}}</dd>
<dt>Threshold</dt><dd>{{printf "%.6f" .Alert.Threshold}}</dd>
<dt>Baseline windows</dt><dd>{{.Alert.BaselineWindows}}</dd>
<dt>Warning</dt><dd>{{if .Alert.Warning}}{{.Alert.Warning}}{{else}}none{{end}}</dd>
</dl>
</section>
<section>
<h2>Verdict reasons</h2>
<ul>{{range .VerdictReasons}}<li>{{.}}</li>{{else}}<li>All release gates passed.</li>{{end}}</ul>
</section>
<section class="limits">
<h2>Claims and limits</h2>
<ul>
<li>Binned NDCC and WDCC values are approximate one-pass estimates with error bars.</li>
<li>This card reports structural drift only. It issues no entity-level verdict and is not fraud detection.</li>
<li>The source paper is a preprint, cited as arXiv:2609.23489v1. VLDB 2027 acceptance is unverified and not claimed.</li>
<li>No exact reproduction of published numbers is claimed on different hardware or sampling.</li>
</ul>
</section>
</main>
</body>
</html>
`
