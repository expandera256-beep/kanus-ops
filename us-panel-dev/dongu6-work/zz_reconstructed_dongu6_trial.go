// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+ deneme projesi / turkdini.com, 2026-12-18)

package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const trialAliveMark = "US deneme sitesi ayakta"

// TrialSiteSpec describes a local offline branded demo site (no live DNS/deploy).
type TrialSiteSpec struct {
	Domain      string
	Brand       string
	Tagline     string
	Headline    string
	Support     string
	Accent      string
	Background  string
	DirName     string
}

func trialSpecForDomain(domain string) TrialSiteSpec {
	d := strings.ToLower(strings.TrimSpace(domain))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	d = strings.Trim(d, "/")
	switch {
	case strings.Contains(d, "turkdini"):
		return TrialSiteSpec{
			Domain:     "turkdini.com",
			Brand:      "Türk Dini",
			Tagline:    "İnanç, kültür ve bilgi",
			Headline:   "Köklerinden gelen bir anlayış",
			Support:    "Bu sayfa US Panel deneme projesidir; canlı hosting/DNS yoktur.",
			Accent:     "#c4a35a",
			Background: "#0f1410",
			DirName:    "turkdini-com",
		}
	default:
		if d == "" {
			d = "deneme.local"
		}
		return TrialSiteSpec{
			Domain:     d,
			Brand:      d,
			Tagline:    "US Panel deneme sitesi",
			Headline:   "Yerel önizleme",
			Support:    "Çevrimdışı deneme; dışarı yayın yok.",
			Accent:     "#d6f25c",
			Background: "#10110e",
			DirName:    sanitizeTrialDir(d),
		}
	}
}

func sanitizeTrialDir(domain string) string {
	out := strings.Builder{}
	for _, r := range strings.ToLower(domain) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out.WriteRune(r)
		} else {
			out.WriteByte('-')
		}
	}
	s := strings.Trim(out.String(), "-")
	if s == "" {
		return "trial-site"
	}
	return s
}

// ScaffoldTrialSite writes a complete offline marketing site under root/trials/<dir>.
func ScaffoldTrialSite(root string, spec TrialSiteSpec) (dir string, files []string, err error) {
	if strings.TrimSpace(root) == "" {
		return "", nil, fmt.Errorf("kök boş")
	}
	dir = filepath.Join(root, "trials", spec.DirName)
	if !insideRoot(root, dir) {
		return "", nil, fmt.Errorf("kök dışı deneme yolu")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", nil, err
	}
	pages := map[string]string{
		"index.html":   trialIndexHTML(spec),
		"site.css":     trialCSS(spec),
		"about.html":   trialAboutHTML(spec),
		"contact.html": trialContactHTML(spec),
		"README.md":    trialReadme(spec),
	}
	for name, body := range pages {
		path := filepath.Join(dir, name)
		if !insideRoot(root, path) {
			return "", nil, fmt.Errorf("kök dışı dosya: %s", name)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			return "", nil, err
		}
		files = append(files, filepath.ToSlash(filepath.Join("trials", spec.DirName, name)))
	}
	return dir, files, nil
}

// (s *session) buildTrialSite scaffolds and optionally serves the trial site locally.
func (s *session) buildTrialSite(domain string) string {
	started := time.Now()
	spec := trialSpecForDomain(domain)
	dir, files, err := ScaffoldTrialSite(s.root, spec)
	if err != nil {
		s.notice = "Deneme sitesi kurulamadı: " + err.Error()
		return s.notice
	}
	url, err := s.serveSite(dir)
	note := "Deneme sitesi yazıldı."
	if err != nil {
		note = "Dosyalar yazıldı; yerel yayın açılamadı."
	} else if err := pageUpTrial(url); err != nil {
		note = "Yayın açıldı ama doğrulama geçmedi."
	} else {
		note = "Site ayakta."
	}
	s.rememberProject(dir)
	s.setRoot(dir)
	s.browse = dir
	s.noteOpen(dir)
	run := projectRun{
		Task: "deneme:" + spec.Domain, Root: dir,
		Reading:    "İstek okundu: " + spec.Domain + " deneme sitesi.",
		Steps:      "1. trials/" + spec.DirName + " oluşturuldu\n2. Sayfalar yazıldı\n3. Yerel yayın",
		OrderTitle: "sonuç",
		OrderBody:  note + "\n" + strings.Join(files, "\n"),
		Files:      files,
		RunLine:    note + "\n" + url,
		Lint:       "statik HTML",
		OK:         note == "Site ayakta.",
		Elapsed:    time.Since(started),
	}
	s.project = run
	s.ran = true
	if run.OK && url != "" {
		s.review = "İnceleme geçti. " + url
		s.visual = url
	} else {
		s.review = "İnceleme kaldı. " + note
	}
	s.notice = note
	s.flow = taskFlow(run, false)
	s.noteLog("işlem", "deneme-sitesi "+spec.Domain)
	s.noteChat("assistant", fmt.Sprintf("%s deneme projesi kuruldu (%d dosya). %s", spec.Brand, len(files), note))
	return note + " " + url
}

func pageUpTrial(url string) error {
	client := &http.Client{Timeout: 2 * time.Second}
	var last error
	for try := 0; try < 8; try++ {
		resp, err := client.Get(url)
		if err != nil {
			last = err
			time.Sleep(30 * time.Millisecond)
			continue
		}
		body := make([]byte, 1<<16)
		n, _ := resp.Body.Read(body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK && strings.Contains(string(body[:n]), trialAliveMark) {
			return nil
		}
		last = fmt.Errorf("sayfa %d", resp.StatusCode)
		time.Sleep(30 * time.Millisecond)
	}
	if last == nil {
		last = fmt.Errorf("sayfa yok")
	}
	return last
}

func trialIndexHTML(s TrialSiteSpec) string {
	return fmt.Sprintf(`<!doctype html>
<html lang="tr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s — %s</title>
<link rel="stylesheet" href="site.css">
</head>
<body>
  <header class="top">
    <a class="brand" href="index.html">%s</a>
    <nav>
      <a href="index.html">Ana</a>
      <a href="about.html">Hakkında</a>
      <a href="contact.html">İletişim</a>
    </nav>
  </header>
  <section class="hero">
    <p class="eyebrow">%s</p>
    <h1>%s</h1>
    <p class="lead">%s</p>
    <p class="cta-row"><a class="cta" href="about.html">Keşfet</a></p>
  </section>
  <section class="band">
    <article>
      <h2>Bilgi</h2>
      <p>İnanç ve kültür üzerine sade, okunabilir içerik iskeleti.</p>
    </article>
    <article>
      <h2>Topluluk</h2>
      <p>Yerel önizleme; canlı domain bağlantısı bu denemede yoktur.</p>
    </article>
    <article>
      <h2>Güven</h2>
      <p>US Panel tarafından çevrimdışı üretildi. Sır ve ödeme yok.</p>
    </article>
  </section>
  <footer>
    <p id="durum">%s</p>
    <p class="fine">Deneme alanı · %s · canlı DNS yok</p>
  </footer>
</body>
</html>
`, s.Brand, s.Tagline, s.Brand, s.Tagline, s.Headline, s.Support, trialAliveMark, s.Domain)
}

func trialAboutHTML(s TrialSiteSpec) string {
	return fmt.Sprintf(`<!doctype html>
<html lang="tr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Hakkında — %s</title>
<link rel="stylesheet" href="site.css">
</head>
<body>
  <header class="top">
    <a class="brand" href="index.html">%s</a>
    <nav>
      <a href="index.html">Ana</a>
      <a href="about.html">Hakkında</a>
      <a href="contact.html">İletişim</a>
    </nav>
  </header>
  <main class="page">
    <h1>Hakkında</h1>
    <p>%s için US Panel deneme iskeleti. Metinler yer tutucudur; üretim içeriği değildir.</p>
    <p id="durum">%s</p>
  </main>
</body>
</html>
`, s.Brand, s.Brand, s.Domain, trialAliveMark)
}

func trialContactHTML(s TrialSiteSpec) string {
	return fmt.Sprintf(`<!doctype html>
<html lang="tr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>İletişim — %s</title>
<link rel="stylesheet" href="site.css">
</head>
<body>
  <header class="top">
    <a class="brand" href="index.html">%s</a>
    <nav>
      <a href="index.html">Ana</a>
      <a href="about.html">Hakkında</a>
      <a href="contact.html">İletişim</a>
    </nav>
  </header>
  <main class="page">
    <h1>İletişim</h1>
    <p>Bu deneme form göndermez. Canlı e-posta/SMTP kapalıdır.</p>
    <form onsubmit="return false;">
      <label>Ad<input name="name" autocomplete="off"></label>
      <label>Not<textarea name="note" rows="4"></textarea></label>
      <button type="submit">Gönder (devre dışı)</button>
    </form>
    <p id="durum">%s</p>
  </main>
</body>
</html>
`, s.Brand, s.Brand, trialAliveMark)
}

func trialCSS(s TrialSiteSpec) string {
	return fmt.Sprintf(`:root {
  color-scheme: dark;
  --bg: %s;
  --ink: #f3eee2;
  --muted: #b7b09f;
  --accent: %s;
  --line: rgba(243,238,226,.14);
}
* { box-sizing: border-box; }
html, body { margin: 0; min-height: 100%%; background: var(--bg); color: var(--ink);
  font-family: "Palatino Linotype", Palatino, "Book Antiqua", Georgia, serif; }
a { color: var(--accent); text-decoration: none; }
.top { display: flex; justify-content: space-between; align-items: center;
  padding: 22px 7vw; border-bottom: 1px solid var(--line); position: sticky; top: 0;
  background: color-mix(in srgb, var(--bg) 92%%, black); backdrop-filter: blur(8px); }
.brand { font-weight: 700; letter-spacing: .04em; font-size: 1.15rem; color: var(--ink); }
nav { display: flex; gap: 18px; font-size: .95rem; }
.hero { min-height: 72vh; display: grid; align-content: end; gap: 14px;
  padding: 12vh 7vw 8vh; background:
  radial-gradient(1200px 500px at 70%% -10%%, color-mix(in srgb, var(--accent) 28%%, transparent), transparent 60%%),
  linear-gradient(180deg, transparent, rgba(0,0,0,.35)); }
.eyebrow { text-transform: uppercase; letter-spacing: .18em; color: var(--accent); font-size: .78rem; margin: 0; }
h1 { font-size: clamp(2.4rem, 6vw, 4.4rem); line-height: 1.05; margin: 0; max-width: 12ch; }
.lead { max-width: 36rem; color: var(--muted); font-size: 1.15rem; }
.cta { display: inline-block; padding: .85rem 1.4rem; background: var(--accent); color: #1a1408;
  font-weight: 700; border-radius: 999px; }
.band { display: grid; grid-template-columns: repeat(3, minmax(0,1fr)); gap: 18px; padding: 4vh 7vw 8vh; }
.band article { border-top: 1px solid var(--line); padding-top: 1rem; }
.band h2 { font-size: 1.1rem; margin: 0 0 .4rem; }
.band p, .page p { color: var(--muted); line-height: 1.55; }
.page { padding: 8vh 7vw; max-width: 44rem; }
footer { padding: 2rem 7vw 3rem; border-top: 1px solid var(--line); color: var(--muted); }
#durum { color: var(--accent); }
.fine { font-size: .85rem; }
label { display: grid; gap: .35rem; margin: 1rem 0; }
input, textarea, button { font: inherit; padding: .7rem .8rem; border-radius: 10px;
  border: 1px solid var(--line); background: #182018; color: var(--ink); }
button { background: var(--accent); color: #1a1408; font-weight: 700; width: fit-content; }
@media (max-width: 800px) {
  .band { grid-template-columns: 1fr; }
  nav { gap: 12px; font-size: .85rem; }
}
`, s.Background, s.Accent)
}

func trialReadme(s TrialSiteSpec) string {
	return fmt.Sprintf("# %s (US Panel deneme)\n\nDomain: `%s`\n\nBu klasör çevrimdışı deneme projesidir. Canlı DNS, hosting veya ödeme yoktur.\n\nÇalıştırma: panelden **Deneme: turkdini.com** veya `trial-build` op.\n", s.Brand, s.Domain)
}

func wantsTrialSite(task string) bool {
	low := strings.ToLower(task)
	if strings.Contains(low, "turkdini") {
		return true
	}
	return strings.Contains(low, "deneme site") || strings.Contains(low, "trial site") || strings.Contains(low, "deneme proje")
}

func trialDomainFromTask(task string) string {
	low := strings.ToLower(task)
	if strings.Contains(low, "turkdini") {
		return "turkdini.com"
	}
	fields := strings.Fields(task)
	for _, f := range fields {
		if strings.Contains(f, ".") && !strings.Contains(f, "://") {
			return strings.Trim(f, ".,")
		}
	}
	return "turkdini.com"
}
