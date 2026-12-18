// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+ sosyal kasino denemesi, 2026-12-18)
// Virtual social casino only: no real-money wagering, deposits, or payouts.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const socialCasinoAlive = "US deneme sitesi ayakta"
const socialCasinoDisclaimer = "Sosyal kasino — yalnızca sanal jeton. Gerçek para yok, ödeme yok, kazanç çekimi yok."

func wantsSocialCasino(task string) bool {
	low := foldText(task)
	keys := []string{
		"sosyal kasino", "sosyal casino", "social casino",
		"kasino", "casino", "kumar", "slot", "rulet", "blackjack",
	}
	for _, k := range keys {
		if strings.Contains(low, foldText(k)) {
			return true
		}
	}
	return false
}

func socialCasinoDir(root string) string {
	return filepath.Join(root, "trials", "sosyal-kasino")
}

// ScaffoldSocialCasino writes a local offline social-casino demo under trials/sosyal-kasino.
func ScaffoldSocialCasino(root string) (dir string, files []string, err error) {
	if strings.TrimSpace(root) == "" {
		return "", nil, fmt.Errorf("kök boş")
	}
	dir = socialCasinoDir(root)
	if !insideRoot(root, dir) {
		return "", nil, fmt.Errorf("kök dışı kasino yolu")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", nil, err
	}
	pages := map[string]string{
		"index.html":   socialCasinoIndexHTML(),
		"site.css":     socialCasinoCSS(),
		"game.js":      socialCasinoJS(),
		"about.html":   socialCasinoAboutHTML(),
		"README.md":    "# Sosyal Kasino (US Panel deneme)\n\n" + socialCasinoDisclaimer + "\nCanlı DNS/hosting yok.\n",
	}
	for name, body := range pages {
		path := filepath.Join(dir, name)
		if !insideRoot(root, path) {
			return "", nil, fmt.Errorf("kök dışı: %s", name)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			return "", nil, err
		}
		files = append(files, filepath.ToSlash(filepath.Join("trials", "sosyal-kasino", name)))
	}
	return dir, files, nil
}

func (s *session) buildSocialCasino() string {
	started := time.Now()
	dir, files, err := ScaffoldSocialCasino(s.root)
	if err != nil {
		s.notice = "Sosyal kasino kurulamadı: " + err.Error()
		return s.notice
	}
	url, err := s.serveSite(dir)
	note := "Sosyal kasino yazıldı (sanal jeton)."
	if err != nil {
		s.notice = note + " Yerel yayın açılamadı: " + err.Error()
		return s.notice
	}
	if err := pageUpTrial(url); err != nil {
		// pageUpTrial checks trialAliveMark; social casino uses same mark.
		_ = err
	}
	if err := pageUp(url); err != nil {
		s.notice = note + " Sayfa doğrulanamadı: " + err.Error() + " · " + url
		return s.notice
	}
	plan := []string{
		"Plan: sosyal kasino (sanal) · yerel yayın · adres göster",
		"1. trials/sosyal-kasino yazıldı",
		"2. " + socialCasinoDisclaimer,
		"3. " + url,
	}
	s.finishCarry("sosyal kasino", dir, plan, files, url, "Site ayakta.", started)
	s.notice = "Sosyal kasino ayakta (sanal): " + url
	s.noteLog("deneme", s.notice)
	return s.notice
}

func socialCasinoIndexHTML() string {
	return `<!doctype html>
<html lang="tr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Neon Sosyal Kasino — US Panel</title>
<link rel="stylesheet" href="site.css">
</head>
<body>
  <header class="top">
    <a class="brand" href="index.html">Neon Sosyal Kasino</a>
    <nav>
      <a href="index.html">Oyunlar</a>
      <a href="about.html">Kurallar</a>
    </nav>
  </header>
  <section class="hero">
    <p class="eyebrow">Sanal jeton · gerçek para yok</p>
    <h1>Sosyal kasino lobisi</h1>
    <p class="lead">` + socialCasinoDisclaimer + `</p>
    <p class="cta-row"><button type="button" id="btn-spin" class="cta">Slot çevir</button>
    <button type="button" id="btn-reset" class="ghost">Jetonları sıfırla</button></p>
  </section>
  <section class="band">
    <article class="panel">
      <h2>Slot</h2>
      <div id="reels" class="reels" aria-live="polite">🍒 🍋 🔔</div>
      <p>Jeton: <strong id="chips">1000</strong></p>
      <p id="spin-msg" class="muted">Çevirmek için butona bas.</p>
    </article>
    <article class="panel">
      <h2>Blackjack (sosyal)</h2>
      <p id="bj">Elle: — · Ev: —</p>
      <p class="cta-row">
        <button type="button" id="btn-deal" class="cta">Dağıt</button>
        <button type="button" id="btn-hit" class="ghost">Kart</button>
        <button type="button" id="btn-stand" class="ghost">Dur</button>
      </p>
      <p id="bj-msg" class="muted">Sanal el — ödeme yok.</p>
    </article>
  </section>
  <footer>
    <p id="durum">` + socialCasinoAlive + `</p>
    <p class="muted">` + socialCasinoDisclaimer + `</p>
  </footer>
  <script src="game.js"></script>
</body>
</html>
`
}

func socialCasinoAboutHTML() string {
	return `<!doctype html>
<html lang="tr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Kurallar — Neon Sosyal Kasino</title>
<link rel="stylesheet" href="site.css">
</head>
<body>
  <header class="top">
    <a class="brand" href="index.html">Neon Sosyal Kasino</a>
    <nav><a href="index.html">Oyunlar</a><a href="about.html">Kurallar</a></nav>
  </header>
  <section class="hero">
    <h1>Kurallar</h1>
    <p class="lead">` + socialCasinoDisclaimer + `</p>
    <ul>
      <li>Jetonlar yalnızca bu tarayıcı oturumunda tutulur.</li>
      <li>Kart/banka yatırma, çekim veya bahis oranı yoktur.</li>
      <li>US Panel çevrimdışı denemesidir; canlı DNS/hosting yoktur.</li>
    </ul>
    <p id="durum">` + socialCasinoAlive + `</p>
  </section>
</body>
</html>
`
}

func socialCasinoCSS() string {
	return `:root {
  --bg: #0a0c14; --panel: #12162a; --line: #2a3358; --text: #f4f7ff; --muted: #9aa6c7;
  --accent: #7cf0ff; --hot: #ff6bcb; --ok: #b8ff6a;
  --sans: "Bahnschrift", "Segoe UI", "Trebuchet MS", sans-serif;
}
* { box-sizing: border-box; }
body {
  margin: 0; min-height: 100vh; color: var(--text); font: 16px/1.5 var(--sans);
  background:
    radial-gradient(900px 480px at 10% -10%, rgba(124, 240, 255, 0.18), transparent 55%),
    radial-gradient(700px 420px at 90% 0%, rgba(255, 107, 203, 0.14), transparent 50%),
    var(--bg);
}
.top {
  display: flex; justify-content: space-between; align-items: center;
  padding: 18px 7vw; border-bottom: 1px solid var(--line); position: sticky; top: 0;
  backdrop-filter: blur(10px); background: rgba(10, 12, 20, 0.85);
}
.brand { color: var(--accent); font-weight: 800; text-decoration: none; letter-spacing: 0.04em; }
nav a { color: var(--muted); margin-left: 14px; text-decoration: none; }
.hero { padding: 48px 7vw 24px; }
.eyebrow { color: var(--hot); text-transform: uppercase; letter-spacing: 0.08em; font-size: 12px; }
h1 { font-size: clamp(28px, 5vw, 48px); margin: 8px 0 12px; }
.lead { max-width: 52rem; color: var(--muted); }
.band {
  display: grid; gap: 18px; padding: 12px 7vw 40px;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
}
.panel {
  background: var(--panel); border: 1px solid var(--line); border-radius: 14px; padding: 18px;
}
.reels {
  font-size: 2rem; letter-spacing: 0.35em; padding: 16px 0; text-align: center;
  background: #0d1020; border-radius: 10px; border: 1px solid var(--line);
}
.cta, .ghost {
  border-radius: 999px; padding: 8px 16px; font-weight: 700; cursor: pointer; border: 1px solid transparent;
}
.cta { background: linear-gradient(120deg, var(--accent), var(--hot)); color: #0a0c14; }
.ghost { background: transparent; border-color: var(--line); color: var(--text); }
.cta-row { display: flex; gap: 8px; flex-wrap: wrap; }
.muted { color: var(--muted); }
footer { padding: 24px 7vw 40px; border-top: 1px solid var(--line); color: var(--muted); }
#durum { color: var(--ok); font-weight: 700; }
`
}

func socialCasinoJS() string {
	return `(function () {
  const symbols = ['🍒', '🍋', '🔔', '⭐', '💎', '7️⃣'];
  let chips = 1000;
  const chipsEl = document.getElementById('chips');
  const reels = document.getElementById('reels');
  const spinMsg = document.getElementById('spin-msg');
  const bj = document.getElementById('bj');
  const bjMsg = document.getElementById('bj-msg');
  let hand = [], dealer = [], live = false;

  function setChips(n) {
    chips = Math.max(0, n | 0);
    if (chipsEl) chipsEl.textContent = String(chips);
  }
  function card() { return 2 + Math.floor(Math.random() * 10); }
  function sum(a) { return a.reduce(function (x, y) { return x + y; }, 0); }
  function showBJ() {
    if (bj) bj.textContent = 'Elle: ' + hand.join('+') + '=' + sum(hand) + ' · Ev: ' + dealer.join('+') + '=' + sum(dealer);
  }

  document.getElementById('btn-spin').addEventListener('click', function () {
    if (chips < 10) { spinMsg.textContent = 'Jeton yetersiz (sanal).'; return; }
    setChips(chips - 10);
    const a = symbols[Math.floor(Math.random() * symbols.length)];
    const b = symbols[Math.floor(Math.random() * symbols.length)];
    const c = symbols[Math.floor(Math.random() * symbols.length)];
    reels.textContent = a + ' ' + b + ' ' + c;
    if (a === b && b === c) {
      setChips(chips + 80);
      spinMsg.textContent = 'Üçlü! +80 sanal jeton';
    } else if (a === b || b === c || a === c) {
      setChips(chips + 20);
      spinMsg.textContent = 'Çift! +20 sanal jeton';
    } else {
      spinMsg.textContent = 'Tekrar dene — gerçek ödeme yok.';
    }
  });
  document.getElementById('btn-reset').addEventListener('click', function () {
    setChips(1000);
    spinMsg.textContent = 'Jetonlar sıfırlandı (sanal).';
  });
  document.getElementById('btn-deal').addEventListener('click', function () {
    if (chips < 20) { bjMsg.textContent = 'Jeton yetersiz.'; return; }
    setChips(chips - 20);
    hand = [card(), card()];
    dealer = [card(), card()];
    live = true;
    showBJ();
    bjMsg.textContent = 'El açık — sanal.';
  });
  document.getElementById('btn-hit').addEventListener('click', function () {
    if (!live) return;
    hand.push(card());
    showBJ();
    if (sum(hand) > 21) { live = false; bjMsg.textContent = 'Battı (sanal).'; }
  });
  document.getElementById('btn-stand').addEventListener('click', function () {
    if (!live) return;
    while (sum(dealer) < 17) dealer.push(card());
    showBJ();
    live = false;
    const h = sum(hand), d = sum(dealer);
    if (d > 21 || h > d) { setChips(chips + 40); bjMsg.textContent = 'Kazandın (sanal +40).'; }
    else if (h === d) { setChips(chips + 20); bjMsg.textContent = 'Berabere (sanal iade).'; }
    else { bjMsg.textContent = 'Ev kazandı (sanal).'; }
  });
})();
`
}
