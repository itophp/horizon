package mail

import (
	"strings"
	"testing"

	"github.com/emersion/go-message"
)

func TestInboundNewsletterPreservesSafeFormatting(t *testing.T) {
	entity, err := message.Read(strings.NewReader("Content-Type: text/html; charset=utf-8\r\n\r\n" +
		`<style>@import "https://example.test/a.css";</style><script>bad()</script>` +
		`<body style="background-image:url(https://example.test/Body.png)">` +
		`<table width="100%" cellpadding="0" background="https://example.test/Legacy.png"><tr>` +
		`<td style="background-color:#3264ff; padding:24px; background-image:url(&quot;https://example.test/Hero.png?size=2&amp;crop=1&quot;); background-size:cover; position:fixed">` +
		`<span style="display:none">Preview</span><strong style="color:#ffffff">October</strong>` +
		`<img src="https://example.test/banner.png" alt="Banner" onerror="bad()">` +
		`<img src="http://example.test/image.png"><img src="mailto:invalid@example.test">` +
		`</td><td style="background: #fff url('https://example.test/Wide.png') center/cover no-repeat">Wide</td></tr></table></body>`))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseMIME(entity, 4096)
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{
		`width="100%"`, `cellpadding="0"`, "background-color", "#3264ff", "padding", "24px", "display", "none", "#ffffff",
		`src="https://example.test/banner.png"`,
		`<body style="background-image: url(https://example.test/Body.png)">`,
		`background="https://example.test/Legacy.png"`,
		`background-image: url(&#34;https://example.test/Hero.png?size=2&amp;crop=1&#34;)`,
		`background-size: cover`,
		`background: #fff url(&#39;https://example.test/Wide.png&#39;) center/cover no-repeat`,
	} {
		if !strings.Contains(parsed.HTML, wanted) {
			t.Errorf("missing %q from %s", wanted, parsed.HTML)
		}
	}
	for _, blocked := range []string{"<style", "@import", "<script", "bad()", "position", "onerror", "http://", "mailto:"} {
		if strings.Contains(parsed.HTML, blocked) {
			t.Errorf("unexpected %q in %s", blocked, parsed.HTML)
		}
	}
}

func TestInboundHTMLRejectsUnsupportedBackgroundSources(t *testing.T) {
	input := `<table background="//example.test/relative.png"><tr>` +
		`<td style="background-image: url(http://example.test/insecure.png)">HTTP</td>` +
		`<td style="background-image: url('data:image/png;base64,invalid')">Data</td>` +
		`<td style="background: url('javascript:bad()') center">Script</td>` +
		`<td style="background: url(https://example.test/safe.png), url(//example.test/relative.png)">Mixed</td>` +
		`<td style="background-image: image-set('https://example.test/other.png' 1x)">Image set</td>` +
		`</tr></table>`
	out, err := sanitizeHTML(inboundHTMLPolicy(), input, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "background") {
		t.Fatalf("unsupported background source survived: %s", out)
	}
}

func TestRenderMarkdownSanitizesHTML(t *testing.T) {
	text, html, err := RenderMarkdown("# Title\n\n<script>alert(1)</script>\n\n[unsafe](javascript:alert(1)) [safe](https://example.test)")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text, "Title") || strings.Contains(text, "# Title") || strings.Contains(text, "https://example.test") {
		t.Fatalf("plain alternative was not rendered: %q", text)
	}
	if strings.Contains(html, "<script>") || strings.Contains(html, "javascript:") {
		t.Fatalf("unsafe HTML survived: %s", html)
	}
	if !strings.Contains(html, "<h1>Title</h1>") || !strings.Contains(html, `href="https://example.test"`) {
		t.Fatalf("safe markdown was not rendered: %s", html)
	}
}

func TestSanitizeHTMLRejectsOversizeInput(t *testing.T) {
	if _, err := SanitizeHTML("<p>"+strings.Repeat("a", 11)+"</p>", 10); err == nil {
		t.Fatal("oversize HTML was accepted")
	}
}
