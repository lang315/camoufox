package camoufox_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

// geoPage reads the geolocation permission, then asks for a position, and writes
// both into the DOM: the calls are the page's own, because evaluate is not (#385).
// ?watch asks with watchPosition, ?query asks for no position.
const geoPage = `<!doctype html><title></title><p id="state"></p><p id="position"></p><script>
const put = (id, v) => { document.getElementById(id).textContent ||= v; };
const at = p => put("position", p.coords.latitude + "," + p.coords.longitude + "," + p.coords.accuracy);
const failed = e => put("position", "error " + e.code);
navigator.permissions.query({name: "geolocation"}).then(s => {
  put("state", s.state);
  if (location.search === "?query") return;
  setTimeout(put, 15000, "position", "no callback");
  const ask = location.search === "?watch" ? "watchPosition" : "getCurrentPosition";
  navigator.geolocation[ask](at, failed, {timeout: 10000});
});
</script>`

// lateWatchPage holds navigator.geolocation from load, starts a watch on a click
// and lists every answer.
const lateWatchPage = `<!doctype html><title></title><button id="watch">watch</button><ol id="answers"></ol><script>
const geo = navigator.geolocation;
const add = v => { document.getElementById("answers").appendChild(document.createElement("li")).textContent = v; };
document.getElementById("watch").onclick = () => geo.watchPosition(
  p => add(p.coords.latitude + "," + p.coords.longitude + "," + p.coords.accuracy),
  e => add("error " + e.code), {timeout: 10000});
</script>`

// The launch position and a context's own, as geoPage writes them.
const (
	launchAt  = "52.52,13.4,11"
	contextAt = "35.68,139.69,77"
)

func launchPosition() camoufox.Option {
	return camoufox.WithConfig(&config.Config{
		GeolocationLatitude:  config.Float64(52.52),
		GeolocationLongitude: config.Float64(13.4),
		GeolocationAccuracy:  config.Float64(11),
	})
}

func setContextPosition(t *testing.T, ctx context.Context, bc *camoufox.BrowserContext) {
	t.Helper()
	if err := bc.SetGeolocation(ctx, &juggler.Geolocation{Latitude: 35.68, Longitude: 139.69, Accuracy: config.Float64(77)}); err != nil {
		t.Fatal(err)
	}
}

func geoServer(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/position":
			fmt.Fprint(w, geoPage)
		case "/embeds-position":
			fmt.Fprintf(w, `<!doctype html><title></title><iframe allow="geolocation" src="http://%s/position"></iframe>`,
				strings.Replace(r.Host, "127.0.0.1", "localhost", 1))
		case "/watch-later":
			fmt.Fprint(w, lateWatchPage)
		default:
			fmt.Fprint(w, "<!doctype html><title></title>")
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func launchForGeo(t *testing.T, ctx context.Context, opts ...camoufox.Option) *camoufox.Browser {
	t.Helper()
	opts = append([]camoufox.Option{camoufox.WithExecutablePath(browserBinary(t)), camoufox.WithHeadless(true)}, opts...)
	b, err := camoufox.Launch(ctx, opts...)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

func newContext(t *testing.T, ctx context.Context, b *camoufox.Browser) *camoufox.BrowserContext {
	t.Helper()
	bc, err := b.NewContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return bc
}

// openOrigin opens a page on the origin, so that a grant made next is in place
// before the page that asks loads.
func openOrigin(t *testing.T, ctx context.Context, bc *camoufox.BrowserContext, origin string, grant ...string) *camoufox.Page {
	t.Helper()
	p, err := bc.NewPage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Goto(ctx, origin+"/"); err != nil {
		t.Fatal(err)
	}
	if len(grant) > 0 {
		if err := bc.GrantPermissions(ctx, origin, grant); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// written is what the page's script put into the element, "" when it put nothing in time.
func written(t *testing.T, ctx context.Context, p *camoufox.Page, id string) string {
	t.Helper()
	if _, err := p.WaitFor(ctx, "#"+id+":not(:empty)", camoufox.WaitForOptions{Timeout: 20 * time.Second}); err != nil {
		t.Errorf("the page wrote no %s: %v", id, err)
		return ""
	}
	return evalString(t, ctx, p, fmt.Sprintf(`document.getElementById(%q).textContent`, id))
}

func checkGeo(t *testing.T, ctx context.Context, p *camoufox.Page, url, state, position string) {
	t.Helper()
	if err := p.Goto(ctx, url); err != nil {
		t.Fatal(err)
	}
	if got := written(t, ctx, p, "state"); got != state {
		t.Errorf("%s: permissions.query = %q, want %q", url, got, state)
	}
	if got := written(t, ctx, p, "position"); got != position {
		t.Errorf("%s: position = %q, want %q", url, got, position)
	}
}

// #577, a measurement and a control rather than a reproduction: it is expected to
// pass without a fix. A context's own position answers its page, once and in a
// watch, while a context without one reads the launch position.
func TestContextPositionWinsOverLaunchPosition(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	origin := geoServer(t)
	b := launchForGeo(t, ctx, launchPosition())

	own := newContext(t, ctx, b)
	setContextPosition(t, ctx, own)
	p := openOrigin(t, ctx, own, origin, "geolocation")
	checkGeo(t, ctx, p, origin+"/position", "granted", contextAt)
	checkGeo(t, ctx, p, origin+"/position?watch", "granted", contextAt)

	other := openOrigin(t, ctx, newContext(t, ctx, b), origin)
	checkGeo(t, ctx, other, origin+"/position", "granted", launchAt)
}

// #788: a cross-site iframe has a process of its own, and the context's position
// is an override in each process. An iframe without it answers the launch's.
func TestContextPositionReachesACrossSiteIframe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	origin := geoServer(t)
	b := launchForGeo(t, ctx, launchPosition())
	bc := newContext(t, ctx, b)
	setContextPosition(t, ctx, bc)
	p := openOrigin(t, ctx, bc, origin, "geolocation")
	if err := p.Goto(ctx, origin+"/embeds-position"); err != nil {
		t.Fatal(err)
	}

	for _, want := range []struct{ id, text string }{{"state", "granted"}, {"position", contextAt}} {
		var got any
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			for _, f := range p.Frames() {
				if strings.HasPrefix(f.URL(), "http://localhost:") {
					// The frame's context can go while it loads; the next round reads the new one.
					got, _ = f.Evaluate(ctx, fmt.Sprintf(`document.getElementById(%q)?.textContent || ""`, want.id))
				}
			}
			if got != nil && got != "" {
				break
			}
		}
		if got != want.text {
			t.Errorf("the cross-site iframe's %s = %v, want %q", want.id, got, want.text)
		}
	}
}

// watchUntil starts the page's watch and waits for its nth answer, then returns
// every answer so far.
func watchUntil(t *testing.T, ctx context.Context, p *camoufox.Page, n int) []string {
	t.Helper()
	if err := p.Click(ctx, "#watch"); err != nil {
		t.Fatal(err)
	}
	nth := fmt.Sprintf("#answers li:nth-child(%d)", n)
	if _, err := p.WaitFor(ctx, nth, camoufox.WaitForOptions{Timeout: 30 * time.Second}); err != nil {
		t.Fatalf("the watch did not answer %d times: %v", n, err)
	}
	return answers(t, ctx, p)
}

func answers(t *testing.T, ctx context.Context, p *camoufox.Page) []string {
	t.Helper()
	return strings.Split(evalString(t, ctx, p, `Array.from(document.querySelectorAll("#answers li"), e => e.textContent).join(";")`), ";")
}

func checkAnswers(t *testing.T, who string, got []string, want string) {
	t.Helper()
	for _, a := range got {
		if a != want {
			t.Errorf("%s answered %q, want only %q", who, got, want)
			return
		}
	}
}

// #577: a position set after the page already holds navigator.geolocation is the
// only one a watch started then reads.
func TestPositionSetAfterLoadWinsInWatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	origin := geoServer(t)
	b := launchForGeo(t, ctx, launchPosition())
	bc := newContext(t, ctx, b)
	p := openOrigin(t, ctx, bc, origin)
	if err := p.Goto(ctx, origin+"/watch-later"); err != nil {
		t.Fatal(err)
	}
	setContextPosition(t, ctx, bc)
	if err := bc.GrantPermissions(ctx, origin, []string{"geolocation"}); err != nil {
		t.Fatal(err)
	}
	watchUntil(t, ctx, p, 1)

	// A further answer to p is what is on trial, so something must show that one
	// had its chance: a watch in a context without a position of its own, started
	// now, whose third answer comes after the launch position's provider has sent
	// it round to every watcher again.
	witness := openOrigin(t, ctx, newContext(t, ctx, b), origin)
	if err := witness.Goto(ctx, origin+"/watch-later"); err != nil {
		t.Fatal(err)
	}
	checkAnswers(t, "the watch without a position of its own", watchUntil(t, ctx, witness, 3), launchAt)
	checkAnswers(t, "the watch with the context's position", answers(t, ctx, p), contextAt)
}

// #578: a denied permission refuses the launch position too, whether the deny is a
// context grant that omits geolocation or permissions.default.geo=2. Without a
// deny the position is delivered.
func TestDenyRefusesLaunchPosition(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	origin := geoServer(t)
	b := launchForGeo(t, ctx, launchPosition())

	denied := openOrigin(t, ctx, newContext(t, ctx, b), origin, "notifications")
	checkGeo(t, ctx, denied, origin+"/position", "denied", "error 1")
	free := openOrigin(t, ctx, newContext(t, ctx, b), origin)
	checkGeo(t, ctx, free, origin+"/position", "granted", launchAt)

	blocked := launchForGeo(t, ctx, launchPosition(), camoufox.WithFirefoxUserPref("permissions.default.geo", 2))
	p := openOrigin(t, ctx, newContext(t, ctx, blocked), origin)
	checkGeo(t, ctx, p, origin+"/position", "denied", "error 1")
}

// #576: a context's own position and grant read "granted" on a host whose OS
// denies location. The hosted Windows runner denies it. Linux has no OS location
// permission, so there this passes without exercising the deny.
func TestContextPositionGrantedWhereOSDenies(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	origin := geoServer(t)
	b := launchForGeo(t, ctx)

	// The control: granted, with no position of its own, so the OS permission shows.
	// It asks for no position, which a denying host never answers (#572).
	bare := openOrigin(t, ctx, newContext(t, ctx, b), origin, "geolocation")
	if err := bare.Goto(ctx, origin+"/position?query"); err != nil {
		t.Fatal(err)
	}
	host := written(t, ctx, bare, "state")
	t.Logf("a granted context without a position reads %q", host)
	if runtime.GOOS == "windows" && os.Getenv("GITHUB_ACTIONS") == "true" && host != "prompt" {
		t.Errorf(`a granted context without a position reads %q, want "prompt": the runner no longer denies location, so this test proves nothing`, host)
	}

	own := newContext(t, ctx, b)
	setContextPosition(t, ctx, own)
	p := openOrigin(t, ctx, own, origin, "geolocation")
	checkGeo(t, ctx, p, origin+"/position", "granted", contextAt)
}
