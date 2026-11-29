package main

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestServicesSetupSkipsProducts(t *testing.T) {
	app, h := bookingApp(t) // clinic preset: sells=services
	get := func(p string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", p, nil))
		return rr
	}
	if loc := get("/setup/2").Header().Get("Location"); loc != "/setup/type?picked=1" {
		t.Fatalf("/setup/2 for services: %q", loc)
	}
	b := get("/setup/type?picked=1").Body.String()
	if !strings.Contains(b, `<li class="step step-neutral">Shop</li>`) {
		t.Fatalf("steps: %s", b[strings.Index(b, `class="steps"`):strings.Index(b, `class="steps"`)+300])
	}
	for _, want := range []string{`<li class="step step-neutral" aria-current="step">Services</li>`, `<li class="step">Payment</li>`, ">Where customers find you<", `<li class="step">Chat channels</li>`} {
		if !strings.Contains(b, want) {
			t.Fatalf("booking step lacks %q", want)
		}
	}
	if b := get("/setup/3").Body.String(); !strings.Contains(b, `<a href="/setup/type?picked=1">Services</a>`) || strings.Contains(b, ">Products</li>") {
		t.Fatal("payment step: 2. Services should link back")
	}
	// Setup completes with no products upload.
	soPost(h, "/setup/3", url.Values{"pay_method": {"upi"}, "upi_id": {"clinic@okicici"}})
	soPost(h, "/setup/done", url.Values{})
	if !app.setupDone() || get("/").Header().Get("Location") != "/orders" {
		t.Fatal("setup not done without an upload")
	}
	if o := get("/orders").Body.String(); !strings.Contains(o, `<a href="/products">Services</a>`) || !strings.Contains(o, `>Bookings</a>`) || !strings.Contains(o, "<h1>Bookings</h1>") {
		t.Fatal("a services shop says Services and Bookings")
	}
}

func TestStepLabelsAndPlurals(t *testing.T) {
	app, h := bookingApp(t)
	get := func(p string) string {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", p, nil))
		return rr.Body.String()
	}
	app.S.Set("sells", "products")
	if b := get("/setup/2"); !strings.Contains(b, "<li class=\"step step-neutral\" aria-current=\"step\">Products</li>") || strings.Contains(b, "already set") {
		t.Fatal("products mode changed")
	}
	if o := get("/orders"); !strings.Contains(o, `<a href="/products">Products</a>`) || !strings.Contains(o, `>Orders</a>`) {
		t.Fatal("nav for products")
	}
	eq(t, "1", plural(1, "service"), "1 service")
	eq(t, "0", plural(0, "product"), "0 products")
	app.S.DB.Exec(`UPDATE products SET active=0 WHERE kind<>'service' AND id<>(SELECT MIN(id) FROM products WHERE kind<>'service')`)
	if s := app.haveText(); s != "1 product" {
		t.Fatalf("haveText %q", s)
	}
}

func TestPaymentChooseOne(t *testing.T) {
	app, h := bookingApp(t)
	app.S.Set("pay_link", "https://pay.example/old")
	app.S.Set("pay_note", "Bank X")
	app.S.Set("qr_path", "")
	// Every field is posted (no JS hides them); only the chosen method is saved.
	soPost(h, "/setup/3", url.Values{"pay_method": {"upi"}, "upi_id": {"shop@okhdfc"}, "upi_name": {""},
		"pay_link": {"https://changed.example"}, "pay_note": {"changed"}})
	if app.S.Get("upi_id") != "shop@okhdfc" || app.S.Get("pay_link") != "https://pay.example/old" || app.S.Get("pay_note") != "Bank X" {
		t.Fatalf("saved %q %q %q", app.S.Get("upi_id"), app.S.Get("pay_link"), app.S.Get("pay_note"))
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/setup/3", nil))
	if !strings.Contains(rr.Body.String(), `name="pay_method" value="upi" checked`) {
		t.Fatal("UPI should be the default for INR")
	}
	app.S.Set("currency", "EUR")
	if f := app.payForm("", true); f.Method != "link" {
		t.Fatalf("default for EUR: %s", f.Method)
	}
	// Settings lists what is set, with Edit and Remove.
	app.S.Set("sells", "services")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/settings", nil))
	for _, want := range []string{`<strong>UPI</strong><span class="muted">shop@okhdfc</span>`, `href="/settings?pay=bank#payment">Edit</a>`, `name="pay_remove" value="link"`, "+ Add another way to pay"} {
		if !strings.Contains(rr.Body.String(), want) {
			t.Fatalf("settings lacks %q", want)
		}
	}
	soPost(h, "/settings", url.Values{"pay_remove": {"link"}})
	if app.S.Get("pay_link") != "" || app.S.Get("upi_id") == "" {
		t.Fatal("remove")
	}
}

func TestMigrateBothAndIgnoreOtherKind(t *testing.T) {
	s, dir := setup(t) // the sample: 15 products
	path := filepath.Join(dir, "t.db")
	s.Set("sells", "both")
	s.DB.Close()
	s, _ = OpenStore(path)
	if s.Get("sells") != "products" {
		t.Fatalf("both with products -> %s", s.Get("sells"))
	}
	s.UpsertProduct(Product{SKU: "SVC-X", Name: "Massage", Kind: KindService, Minutes: 60})
	s.DB.Exec(`UPDATE products SET active=0 WHERE kind<>'service'`)
	s.Set("sells", "both")
	s.DB.Close()
	s, _ = OpenStore(path)
	defer s.DB.Close()
	if s.Get("sells") != "services" {
		t.Fatalf("both with only services -> %s", s.Get("sells"))
	}

	// A products shop ignores service rows everywhere, and the page says so.
	app, h := bookingApp(t) // clinic: one service row next to the 15 sample products
	app.S.Set("sells", "products")
	app.Bot.S = app.S
	if ps, _ := app.S.Sellable(); len(ps) != 15 {
		t.Fatalf("sellable %d", len(ps))
	}
	if app.Bot.matchProducts("consultation") != nil {
		t.Fatal("search finds a service in a products shop")
	}
	if app.findProduct("SVC-CON") != nil {
		t.Fatal("UCP finds a service in a products shop")
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/products", nil))
	if b := rr.Body.String(); !strings.Contains(b, "1 service row in your Excel is ignored in a products shop.") || strings.Contains(b, ">Consultation<") {
		t.Fatal("products page: ignored note or hidden row")
	}
	app.S.Set("sells", "services")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/products", nil))
	if !strings.Contains(rr.Body.String(), "15 product rows in your Excel are ignored in a services shop.") {
		t.Fatal("services page note")
	}
}

func TestCatalogShowsTwentyThenMore(t *testing.T) {
	h := newHarness(t)
	for i := 0; i < 10; i++ {
		h.s.UpsertProduct(Product{SKU: fmt.Sprintf("X%d", i), Name: fmt.Sprintf("Zz item %d", i), Price: 1, Stock: 3})
	}
	got := h.say(bad, "what products do you have")
	if !strings.Contains(got, "\n20. ") || strings.Contains(got, "\n21. ") || !strings.Contains(got, "and 5 more, ask for an item by name.") {
		t.Fatalf("catalog %q", got)
	}
}

// "Where do customers find you?": the web page is on by default, and only the picked channels are set up.
func TestSetupReachShowsOnlyPicked(t *testing.T) {
	app, h := bookingApp(t)
	app.S.Set("sells", "products")
	get := func(p string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", p, nil))
		return rr
	}
	if loc := soPost(h, "/setup/3", url.Values{"pay_method": {"upi"}, "upi_id": {"shop@okicici"}}).Header().Get("Location"); loc != "/setup/reach" {
		t.Fatalf("payment goes to %q, want /setup/reach", loc)
	}
	b := get("/setup/reach").Body.String()
	for _, want := range []string{"Where do customers find you?", `name="reach" value="web" checked`, `name="reach" value="telegram" >`, `name="reach" value="whatsapp" >`} {
		if !strings.Contains(b, want) {
			t.Fatalf("reach step lacks %q", want)
		}
	}
	all := get("/setup/4").Body.String() // nothing picked yet: every channel shows
	if !strings.Contains(all, "Connect WhatsApp") || !strings.Contains(all, "@BotFather") {
		t.Fatal("before a pick, step 4 shows every channel")
	}
	if loc := soPost(h, "/setup/reach", url.Values{}).Header().Get("Location"); !strings.HasPrefix(loc, "/setup/reach?msg=") {
		t.Fatalf("no pick: %q", loc)
	}
	if loc := soPost(h, "/setup/reach", url.Values{"reach": {"telegram", "bogus"}}).Header().Get("Location"); loc != "/setup/4" {
		t.Fatalf("pick goes to %q", loc)
	}
	eq(t, "reach", app.S.Get("reach"), "telegram")
	b = get("/setup/4").Body.String()
	if !strings.Contains(b, "@BotFather") || strings.Contains(b, "Connect WhatsApp") || strings.Contains(b, `id="website"`) {
		t.Fatal("step 4 should set up Telegram only")
	}
	if s := get("/settings").Body.String(); !strings.Contains(s, "Connect WhatsApp") || !strings.Contains(s, "@BotFather") {
		t.Fatal("Settings shows every channel")
	}
}

func TestBookingGroups(t *testing.T) {
	at := "2026-11-29 10:00"
	for _, c := range []struct {
		o    Order
		want string
	}{
		{Order{Status: StPaid, BookAt: "2026-11-30 09:00"}, "upcoming"},
		{Order{Status: StAwaiting, BookAt: ""}, "upcoming"},
		{Order{Status: StPaid, BookAt: "2026-11-28 09:00"}, "past"},
		{Order{Status: StDone, BookAt: "2026-11-30 09:00"}, "past"},
		{Order{Status: StCancel, BookAt: "2026-11-30 09:00"}, "cancelled"},
	} {
		eq(t, c.o.BookAt+c.o.Status, bookingGroup(&c.o, at), c.want)
	}
}
