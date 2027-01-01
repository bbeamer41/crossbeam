// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bbeamer41/crossbeam/internal/ai"
	"github.com/bbeamer41/crossbeam/internal/article"
	"github.com/bbeamer41/crossbeam/internal/devices"
	"github.com/bbeamer41/crossbeam/internal/identity"
	"github.com/bbeamer41/crossbeam/internal/radio"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
	"github.com/bbeamer41/crossbeam/internal/wizard"
)

type app struct {
	st      *store.Store
	listen  string
	url     string
	sha     string
	version string
	hosts   hostSet
	lim     *limiter
	tmpl    *template.Template
	radio   Radio
	// ports lists the USB serial ports and detect probes them. Nil uses
	// the devices package. Tests replace them.
	ports  func() []devices.Port
	detect func(context.Context, []devices.Port, devices.Options) ([]devices.Result, error)
	// One Detect at a time, and a pause between runs.
	detectMu   sync.Mutex
	detectBusy bool
	detectLast time.Time
	// hardware, when set, is the wizard's port and sound picture. Nil
	// reads this computer. The other hooks keep tests off the installed
	// Graywolf unit and off hamlib.
	hardware    func() wizard.Snapshot
	graywolfURL string
	startModem  func(context.Context) error
	dial        func(context.Context, string) error
	models      func(context.Context) ([]radio.Model, error)
	wizMu       sync.Mutex
	wiz         *wizard.Session
	// setupCode is the one-time code for the first-run password page,
	// made at start when no password is saved. Empty otherwise.
	setupCode string
	// setupLim slows down guesses of the setup code from one address.
	setupLim *limiter
	// applied is the panel's settings at start. linkApplied and
	// meshApplied are what those parts of Crossbeam opened.
	appliedMu   sync.Mutex
	applied     map[string]string
	linkApplied map[string]string
	meshApplied map[string]string

	// One radio call for every signed-in browser. callRadio is the
	// live node's dial, installed by serve.
	callMu    sync.Mutex
	callRadio radioCaller
	callGen   int
	call      *liveCall
	sessions  sessionSource
}

// detectGap is the shortest time between two Detect runs.
const detectGap = 10 * time.Second

type deviceView struct {
	Path   string
	Label  string
	Driver string
	USBID  string
	Guess  string
	InUse  string
}

type optionView struct {
	Value string
	Label string
}

type fieldView struct {
	RestartNote string
	URLWarning  string
	Key         string
	Label       string
	Example     string
	Help        string
	Value       string
	Kind        string
	Options     []optionView
}

type articleView struct {
	RowID   int64
	Title   string
	Author  string
	Created string
	When    string
	ID      string
	Excerpt string
}

type mailView struct {
	ID   int64
	From string
	To   string
	Body string
	When string
}

type heardView struct {
	Call string
	When string
}

type page struct {
	Title       string
	Station     string
	Authed      bool
	CSRF        string
	Error       string
	Kind        string
	Version     string
	Fields      []fieldView
	RowID       int64
	ArtTitle    string
	Author      string
	ArtID       string
	Created     string
	Body        string
	Packet      string
	Micron      string
	When        string
	Articles    []articleView
	RadioStatus string
	RadioOK     bool
	URLWarning  string
	// Identities and relayed posts, on the settings page.
	Pins     []store.Pin
	IDBlocks []store.Block
	Grace    []store.Grace
	Relays   []store.RelayPost
	IDLog    []store.Audit
	// Starting is true until the station callsign is saved. The panel
	// then shows the first steps and still lists every setting under Advanced.
	Starting     bool
	Saved        bool
	AdvancedOpen bool
	Start        startView
	// RadioNext is true after the callsign is saved until the saved modem
	// address answers a dial. An empty address counts as not answering.
	// RadioQuiet is true when an address is saved and the dial failed.
	// The panel still lists every radio setting.
	RadioNext  bool
	RadioQuiet bool
	// WizardOffer is true after the callsign is saved and one bulletin
	// exists, until the modem answers. The full settings page stays up.
	WizardOffer bool
	Wizard      wizard.View
	// Transcript is the practice prompt, or the live radio call.
	// PromptBye is true after BYE on the practice page.
	Transcript string
	PromptBye  bool
	// ConnectReady is true when a callsign is saved and the radio can
	// be called. ConnectLive is a call that is still going out or up.
	ConnectReady   bool
	ConnectLive    bool
	ConnectPhase   string
	ConnectCall    string
	ConnectFreq    string
	ConnectFreqSet bool
	ConnectFill    string
	Recent         []string
	// Mail is every personal message. Heard is stations heard on the radio.
	Mail  []mailView
	Heard []heardView
	// Older is bulletins older than OlderDays. Zero days shows none.
	Older     []articleView
	OlderDays int
	// Sessions is one line per live connection.
	Sessions []string
	// Rules is the password criteria on the first-launch page.
	Rules []string
	// SetupCode is the accepted setup code, carried in a hidden field
	// when the password page was opened from another computer.
	SetupCode string
	// Callsign is shown in the header after it is saved. Before that the header says Crossbeam.
	Callsign string
	// Devices are the USB serial ports on the settings page. Detected is
	// the last Detect on this page, and DetectNote explains a refused one.
	Devices    []deviceView
	Detected   []devices.Result
	DetectRan  bool
	DetectNote string
}

func (a *app) handler(local bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.serve(w, r, local)
	})
}

func (a *app) serve(w http.ResponseWriter, r *http.Request, local bool) {
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'; object-src 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	r.URL.Path = path.Clean(r.URL.Path)
	if r.URL.Path == "." {
		r.URL.Path = "/"
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if !local && !hostAllowed(r, a.hosts) {
		http.Error(w, "host is not allowed", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodGet {
		if spec, ok := publicAssets[r.URL.Path]; ok {
			a.static(w, r, spec.name, spec.ctype)
			return
		}
	}
	switch {
	case r.URL.Path == "/app.js" && r.Method == http.MethodGet:
		if _, ok := a.requireSession(w, r, local); !ok {
			return
		}
		a.static(w, r, "web/app.js", "text/javascript; charset=utf-8")
	case r.URL.Path == "/setup" && r.Method == http.MethodGet:
		a.setupPage(w, r, local, "", "")
	case r.URL.Path == "/setup" && r.Method == http.MethodPost:
		a.setup(w, r, local)
	case r.URL.Path == "/login" && r.Method == http.MethodGet:
		a.loginPage(w, r, local, "")
	case r.URL.Path == "/login" && r.Method == http.MethodPost:
		a.login(w, r, local, false)
	case r.URL.Path == "/api/login" && r.Method == http.MethodPost:
		a.login(w, r, local, true)
	case r.URL.Path == "/logout" && r.Method == http.MethodPost:
		a.logout(w, r, local, false)
	case r.URL.Path == "/api/logout" && r.Method == http.MethodPost:
		a.logout(w, r, local, true)
	case r.URL.Path == "/" && r.Method == http.MethodGet:
		if _, ok := a.session(r); ok || local {
			http.Redirect(w, r, "/bulletins", http.StatusSeeOther)
			return
		}
		if a.needsPassword(r) {
			http.Redirect(w, r, "/setup", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	case r.URL.Path == "/settings" && r.Method == http.MethodGet:
		a.settingsPage(w, r, local, "")
	case r.URL.Path == "/settings" && r.Method == http.MethodPost:
		a.settingsPost(w, r, local)
	case r.URL.Path == "/identity" && r.Method == http.MethodPost:
		a.identityPost(w, r, local)
	case r.URL.Path == "/relay" && r.Method == http.MethodPost:
		a.relayPost(w, r, local)
	case r.URL.Path == "/devices/detect" && r.Method == http.MethodPost:
		a.detectPost(w, r, local)
	case r.URL.Path == "/api/devices" && r.Method == http.MethodGet:
		a.devicesGet(w, r, local)
	case r.URL.Path == "/api/devices/detect" && r.Method == http.MethodPost:
		a.detectAPI(w, r, local)
	case r.URL.Path == "/compose" && r.Method == http.MethodGet:
		a.composeGet(w, r, local)
	case r.URL.Path == "/compose" && r.Method == http.MethodPost:
		a.composePost(w, r, local)
	case r.URL.Path == "/prompt" && r.Method == http.MethodGet:
		a.promptPage(w, r, local, "", false, "")
	case r.URL.Path == "/prompt" && r.Method == http.MethodPost:
		a.promptPost(w, r, local)
	case r.URL.Path == "/mail" && r.Method == http.MethodGet:
		a.mailPage(w, r, local)
	case r.URL.Path == "/heard" && r.Method == http.MethodGet:
		a.heardPage(w, r, local)
	case r.URL.Path == "/connect" && r.Method == http.MethodGet:
		a.connectPage(w, r, local, "")
	case r.URL.Path == "/connect" && r.Method == http.MethodPost:
		a.connectPost(w, r, local)
	case r.URL.Path == "/api/connect" && r.Method == http.MethodGet:
		a.connectStatus(w, r, local)
	case r.URL.Path == "/radio" && r.Method == http.MethodGet:
		a.radioPage(w, r, local, wizard.View{}, "")
	case r.URL.Path == "/radio" && r.Method == http.MethodPost:
		a.radioPost(w, r, local)
	case r.URL.Path == "/bulletins" && r.Method == http.MethodGet:
		a.articlesPage(w, r, local)
	case r.URL.Path == "/bulletins" && r.Method == http.MethodPost:
		a.agePost(w, r, local)
	case r.URL.Path == "/articles" && r.Method == http.MethodGet:
		a.redirectSignedIn(w, r, local, "/bulletins")
	case r.URL.Path == "/api/session" && r.Method == http.MethodGet:
		a.sessionStatus(w, r, local)
	case r.URL.Path == "/api/status" && r.Method == http.MethodGet:
		a.status(w, r, local)
	case r.URL.Path == "/api/settings" && r.Method == http.MethodGet:
		a.settingsGet(w, r, local)
	case r.URL.Path == "/api/settings" && r.Method == http.MethodPut:
		a.settingsPut(w, r, local)
	case r.URL.Path == "/api/preview" && r.Method == http.MethodPost:
		a.preview(w, r, local)
	case r.URL.Path == "/api/articles" && r.Method == http.MethodGet:
		a.articlesGet(w, r, local)
	case r.URL.Path == "/api/articles" && r.Method == http.MethodPost:
		a.articlesPost(w, r, local)
	case strings.HasPrefix(r.URL.Path, "/api/articles/") && (r.Method == http.MethodGet || r.Method == http.MethodPut):
		a.articleOne(w, r, local)
	case strings.HasPrefix(r.URL.Path, "/bulletins/") && r.Method == http.MethodGet:
		a.articlePage(w, r, local)
	case strings.HasPrefix(r.URL.Path, "/articles/") && r.Method == http.MethodGet:
		a.redirectSignedIn(w, r, local, "/bulletins"+strings.TrimPrefix(r.URL.Path, "/articles"))
	default:
		http.NotFound(w, r)
	}
}

// webAsset is one file the panel serves without a session.
// The stylesheet, the theme script, and the fonts
// are public. theme.js has to load on the sign-in pages before the first
// paint. app.js stays behind the session check.
type webAsset struct {
	name  string
	ctype string
}

var publicAssets = map[string]webAsset{
	"/app.css":                         {name: "web/app.css", ctype: "text/css; charset=utf-8"},
	"/theme.js":                        {name: "web/theme.js", ctype: "text/javascript; charset=utf-8"},
	"/fonts/source-sans-3-latin.woff2": {name: "web/fonts/source-sans-3-latin.woff2", ctype: "font/woff2"},
	"/fonts/source-sans-3-italic-latin.woff2": {name: "web/fonts/source-sans-3-italic-latin.woff2", ctype: "font/woff2"},
	"/fonts/source-serif-4-600-latin.woff2":   {name: "web/fonts/source-serif-4-600-latin.woff2", ctype: "font/woff2"},
	"/fonts/source-serif-4-700-latin.woff2":   {name: "web/fonts/source-serif-4-700-latin.woff2", ctype: "font/woff2"},
	"/fonts/ibm-plex-mono-400-latin.woff2":    {name: "web/fonts/ibm-plex-mono-400-latin.woff2", ctype: "font/woff2"},
	"/fonts/ibm-plex-mono-500-latin.woff2":    {name: "web/fonts/ibm-plex-mono-500-latin.woff2", ctype: "font/woff2"},
}

func (a *app) static(w http.ResponseWriter, r *http.Request, name, contentType string) {
	b, err := webFS.ReadFile(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(b)
}

func (a *app) session(r *http.Request) (string, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return "", false
	}
	csrf, err := a.st.LookupSession(r.Context(), c.Value)
	if err != nil {
		return "", false
	}
	return csrf, true
}

func (a *app) requireSession(w http.ResponseWriter, r *http.Request, local bool) (string, bool) {
	if local {
		return "", true
	}
	csrf, ok := a.session(r)
	if !ok {
		a.unauth(w, r)
		return "", false
	}
	return csrf, true
}

func (a *app) requireChange(w http.ResponseWriter, r *http.Request, local, api bool) (string, bool) {
	if !local && !api {
		csrf, ok := a.requireSession(w, r, false)
		if !ok {
			return "", false
		}
		if err := r.ParseForm(); err != nil {
			a.badForm(w, err)
			return "", false
		}
		if !csrfOK(lastValue(r, "csrf"), csrf) {
			http.Error(w, "The form token is missing or wrong.", http.StatusForbidden)
			return "", false
		}
		return csrf, true
	}
	if _, ok := a.requireSession(w, r, local); !ok {
		return "", false
	}
	if r.Header.Get(requestHeader) != "1" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "X-Crossbeam-Request is required"})
		return "", false
	}
	return "", true
}

func (a *app) unauth(w http.ResponseWriter, r *http.Request) {
	if a.needsPassword(r) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/app.js") {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Open the panel and set the sysop password."})
			return
		}
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/app.js") {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Sign in is required."})
		return
	}
	a.render(w, http.StatusUnauthorized, page{
		Title:   "Sign in",
		Station: "Crossbeam",
		Kind:    "login",
		Version: a.version,
		Error:   "Sign in is required.",
	})
}

// needsPassword reports that the panel is still waiting for its first
// password. A lookup error is treated as already set, so a database
// problem does not open the setup form.
func (a *app) needsPassword(r *http.Request) bool {
	has, err := a.st.HasPassword(r.Context())
	return err == nil && !has
}

func (a *app) loginPage(w http.ResponseWriter, r *http.Request, local bool, msg string) {
	if _, ok := a.session(r); ok || local {
		http.Redirect(w, r, "/bulletins", http.StatusSeeOther)
		return
	}
	if a.needsPassword(r) {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	a.render(w, http.StatusOK, page{
		Title:   "Sign in",
		Station: "Crossbeam",
		Kind:    "login",
		Version: a.version,
		Error:   msg,
	})
}

// setupPage shows the first-run password form. code is the accepted
// setup code when the page was opened from another computer, and is
// carried in a hidden field so the save can be checked too.
func (a *app) setupPage(w http.ResponseWriter, r *http.Request, local bool, msg, code string) {
	if local {
		http.Redirect(w, r, "/bulletins", http.StatusSeeOther)
		return
	}
	if _, ok := a.session(r); ok {
		http.Redirect(w, r, "/bulletins", http.StatusSeeOther)
		return
	}
	if !a.needsPassword(r) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if !fromThisComputer(r, local) && code == "" {
		a.remoteSetupPage(w, r)
		return
	}
	status := http.StatusOK
	if msg != "" {
		status = http.StatusBadRequest
	}
	a.render(w, status, page{
		Title:     "Set the sysop password",
		Station:   "Crossbeam",
		Kind:      "setup",
		Version:   a.version,
		Error:     msg,
		Rules:     store.PasswordRules(),
		SetupCode: code,
	})
}

// remoteSetupPage handles GET /setup from another computer. Without the
// setup code it explains where to find the code.
// shows the password form.
func (a *app) remoteSetupPage(w http.ResponseWriter, r *http.Request) {
	check := a.checkRemoteSetup(r)
	if check.tooBig {
		http.Error(w, "request body is too large", http.StatusRequestEntityTooLarge)
		return
	}
	if check.limited {
		a.setupCodePage(w, http.StatusTooManyRequests, "Too many attempts. Wait a minute and try again.")
		return
	}
	if check.open {
		a.setupPage(w, r, false, "", check.code)
		return
	}
	if check.wrong {
		a.setupCodePage(w, http.StatusForbidden, "That setup code is not right.")
		return
	}
	a.setupCodePage(w, http.StatusForbidden, "")
}

// setupCodePage is the page another computer sees until it sends the
// setup code.
func (a *app) setupCodePage(w http.ResponseWriter, status int, msg string) {
	a.render(w, status, page{
		Title:   "Enter the setup code",
		Station: "Crossbeam",
		Kind:    "setupcode",
		Version: a.version,
		Error:   msg,
	})
}

func (a *app) setup(w http.ResponseWriter, r *http.Request, local bool) {
	if local {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The local socket does not set the panel password."})
		return
	}
	if _, ok := a.session(r); ok || !a.needsPassword(r) {
		a.render(w, http.StatusConflict, page{
			Title: "Sign in", Station: "Crossbeam", Kind: "login", Version: a.version,
			Error: "A password is already set. Sign in.",
		})
		return
	}
	code := ""
	if !fromThisComputer(r, local) {
		check := a.checkRemoteSetup(r)
		if check.tooBig {
			http.Error(w, "request body is too large", http.StatusRequestEntityTooLarge)
			return
		}
		if !check.open {
			if check.limited {
				a.setupCodePage(w, http.StatusTooManyRequests, "Too many attempts. Wait a minute and try again.")
				return
			}
			if check.wrong {
				a.setupCodePage(w, http.StatusForbidden, "That setup code is not right.")
				return
			}
			a.setupCodePage(w, http.StatusForbidden, "")
			return
		}
		code = check.code
		// The code alone opens the password form. The password form
		// always sends both password boxes.
		if _, ok := r.PostForm["password"]; !ok {
			a.setupPage(w, r, false, "", code)
			return
		}
	}
	ip := remoteIP(r)
	if !a.lim.start(ip) {
		a.render(w, http.StatusTooManyRequests, page{
			Title: "Set the sysop password", Station: "Crossbeam", Kind: "setup", Version: a.version,
			Error: "Too many attempts. Wait a minute and try again.",
			Rules: store.PasswordRules(),
		})
		return
	}
	checked := false
	defer func() {
		if !checked {
			a.lim.cancel(ip)
		}
	}()
	if err := r.ParseForm(); err != nil {
		if tooLarge(err) {
			http.Error(w, "request body is too large", http.StatusRequestEntityTooLarge)
			return
		}
		a.setupPage(w, r, false, "The password form could not be read.", code)
		return
	}
	password := lastValue(r, "password")
	repeat := lastValue(r, "repeat")
	if password != repeat {
		checked = true
		a.lim.cancel(ip)
		a.setupPage(w, r, false, store.PasswordMatchRule(), code)
		return
	}
	if err := store.ValidatePassword(password); err != nil {
		checked = true
		a.lim.cancel(ip)
		a.setupPage(w, r, false, err.Error(), code)
		return
	}
	err := a.st.SetInitialPassword(r.Context(), password)
	if errors.Is(err, store.ErrPasswordExists) {
		checked = true
		a.lim.success(ip)
		a.render(w, http.StatusConflict, page{
			Title: "Sign in", Station: "Crossbeam", Kind: "login", Version: a.version,
			Error: "A password is already set. Sign in.",
		})
		return
	}
	if err != nil {
		checked = true
		a.lim.fail(ip)
		a.setupPage(w, r, false, err.Error(), code)
		return
	}
	session, ok, err := a.st.Login(r.Context(), password)
	if err != nil || !ok {
		checked = true
		a.lim.success(ip)
		a.render(w, http.StatusOK, page{
			Title: "Sign in", Station: "Crossbeam", Kind: "login", Version: a.version,
			Error: "The password is saved. Sign in.",
		})
		return
	}
	checked = true
	a.lim.success(ip)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    session.Token,
		Path:     "/",
		MaxAge:   int(session.Expires.Sub(time.Now()).Seconds()),
		Expires:  session.Expires,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, "/bulletins", http.StatusSeeOther)
}

func (a *app) login(w http.ResponseWriter, r *http.Request, local, api bool) {
	if local {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The local socket does not use a password."})
		return
	}
	if a.needsPassword(r) {
		if api {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Open the panel and set the sysop password."})
			return
		}
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	ip := remoteIP(r)
	if !a.lim.start(ip) {
		if api {
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many sign-in attempts. Wait a minute and try again."})
			return
		}
		a.render(w, http.StatusTooManyRequests, page{
			Title: "Sign in", Station: "Crossbeam", Kind: "login", Version: a.version,
			Error: "Too many sign-in attempts. Wait a minute and try again.",
		})
		return
	}
	checked := false
	defer func() {
		if !checked {
			a.lim.cancel(ip)
		}
	}()
	password, err := a.readPassword(r)
	if err != nil {
		if tooLarge(err) {
			http.Error(w, "request body is too large", http.StatusRequestEntityTooLarge)
			return
		}
		if api {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The sign-in request could not be read."})
			return
		}
		a.loginPage(w, r, false, "The sign-in request could not be read.")
		return
	}
	session, ok, err := a.st.Login(r.Context(), password)
	if err != nil {
		http.Error(w, "Sign-in is unavailable.", http.StatusInternalServerError)
		return
	}
	if !ok {
		checked = true
		a.lim.fail(ip)
		if api {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": badPassword})
			return
		}
		a.render(w, http.StatusUnauthorized, page{
			Title: "Sign in", Station: "Crossbeam", Kind: "login", Version: a.version,
			Error: badPassword,
		})
		return
	}
	checked = true
	a.lim.success(ip)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    session.Token,
		Path:     "/",
		MaxAge:   int(session.Expires.Sub(time.Now()).Seconds()),
		Expires:  session.Expires,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	if api {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	http.Redirect(w, r, "/bulletins", http.StatusSeeOther)
}

func (a *app) readPassword(r *http.Request) (string, error) {
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var body struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return "", err
		}
		return body.Password, nil
	}
	if err := r.ParseForm(); err != nil {
		return "", err
	}
	return lastValue(r, "password"), nil
}

func (a *app) logout(w http.ResponseWriter, r *http.Request, local, api bool) {
	if api || local {
		if _, ok := a.requireChange(w, r, local, true); !ok {
			return
		}
	} else if _, ok := a.requireChange(w, r, false, false); !ok {
		return
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = a.st.DeleteSession(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	if api || local {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (a *app) settingsPage(w http.ResponseWriter, r *http.Request, local bool, msg string) {
	a.settingsPageWith(w, r, local, msg, nil, nil)
}

// detectView is one Detect run shown on the settings page.
type detectView struct {
	results []devices.Result
	note    string
}

func (a *app) settingsPageWith(w http.ResponseWriter, r *http.Request, local bool, msg string, detected *detectView, shown map[string]string) {
	csrf, ok := a.requireSession(w, r, local)
	if !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		http.Error(w, "Settings could not be read.", http.StatusInternalServerError)
		return
	}
	if shown != nil {
		current = shown
	}
	status := http.StatusOK
	if msg != "" {
		status = http.StatusBadRequest
	}
	show, quiet := radioPending(current)
	note, radioOK := "", true
	if a.radio != nil {
		note, radioOK = a.radio.Status()
	}
	ctx := r.Context()
	pins, err1 := a.st.Pins(ctx)
	blocks, err2 := a.st.Blocks(ctx)
	grace, err3 := a.st.GraceRows(ctx)
	relays, err4 := a.st.RelayPosts(ctx, 50)
	idlog, err5 := a.st.AuditLog(ctx, 30)
	if errors.Join(err1, err2, err3, err4, err5) != nil && msg == "" {
		msg = "The identity list could not be read."
		status = http.StatusBadRequest
	}
	ports := devices.Mark(a.listPorts(), current)
	view := page{
		Title:        "Settings",
		Station:      stationName(current),
		Authed:       true,
		CSRF:         csrf,
		Error:        msg,
		Kind:         "settings",
		Version:      a.version,
		Fields:       a.fieldViewsFor(r.Context(), current, ports),
		Devices:      deviceViews(ports),
		RadioStatus:  note,
		RadioOK:      radioOK,
		URLWarning:   ai.URLWarning(current[settings.KeyAIURL], nil),
		Starting:     needsCallsign(current),
		Saved:        r.Method == http.MethodGet && msg == "" && shown == nil && r.URL.Query().Get("saved") == "1",
		AdvancedOpen: msg != "" || (note != "" && !radioOK) || ai.URLWarning(current[settings.KeyAIURL], nil) != "",
		RadioNext:    show,
		RadioQuiet:   quiet,
		WizardOffer:  a.wizardOffer(r, current),
		Pins:         pins,
		IDBlocks:     blocks,
		Grace:        grace,
		Relays:       relays,
		IDLog:        idlog,
	}
	saved := current
	if shown != nil {
		if stored, err := a.st.Settings(ctx); err == nil {
			saved = stored
		}
	}
	view.Start.Restart = a.pendingRestart(saved)
	view.Start.PanelChanged = a.panelAddressChanged(saved)

	if detected != nil {
		view.DetectRan = true
		view.Detected = detected.results
		view.DetectNote = detected.note
	}
	a.render(w, status, view)
}

// identityPost pins, unpins, blocks, or unblocks from the Identities
// section. The rules are the same as crossbeam identity.
func (a *app) identityPost(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, false); !ok {
		return
	}
	ids := identity.New(a.st, nil)
	ctx := r.Context()
	target := strings.TrimSpace(r.PostFormValue("target"))
	var err error
	switch r.PostFormValue("op") {
	case "pin":
		_, err = ids.SysopPin(ctx, target, r.PostFormValue("call"))
	case "unpin":
		_, err = ids.Unpin(ctx, target)
	case "block":
		_, err = ids.Block(ctx, target, strings.TrimSpace(r.PostFormValue("reason")))
	case "unblock":
		_, err = ids.Unblock(ctx, target)
	default:
		a.settingsPage(w, r, local, "That identity action is not known.")
		return
	}
	if err != nil {
		a.settingsPage(w, r, local, cleanErr(err))
		return
	}
	http.Redirect(w, r, "/settings#identities", http.StatusSeeOther)
}

// relayPost approves, rejects, or kills a relayed post.
func (a *app) relayPost(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, false); !ok {
		return
	}
	id, perr := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("id")), 10, 64)
	if perr != nil || id < 1 {
		a.settingsPage(w, r, local, "That post is not known.")
		return
	}
	ids := identity.New(a.st, nil)
	var err error
	switch r.PostFormValue("op") {
	case "approve":
		_, err = ids.ApproveRelay(r.Context(), id)
	case "reject":
		_, err = ids.RejectRelay(r.Context(), id)
	case "kill":
		_, err = ids.KillRelay(r.Context(), id)
	default:
		a.settingsPage(w, r, local, "That post action is not known.")
		return
	}
	if err != nil {
		a.settingsPage(w, r, local, cleanErr(err))
		return
	}
	http.Redirect(w, r, "/settings#relayed", http.StatusSeeOther)
}

func (a *app) settingsPost(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, false); !ok {
		return
	}
	patch := map[string]string{}
	for key, values := range r.PostForm {
		if key == "csrf" || len(values) == 0 {
			continue
		}
		patch[key] = values[len(values)-1]
	}
	next, err := a.st.Apply(r.Context(), patch)
	if err != nil {
		current, readErr := a.st.Settings(r.Context())
		if readErr != nil {
			a.settingsPage(w, r, local, cleanErr(err))
			return
		}
		a.settingsPageWith(w, r, local, cleanErr(err), nil, draftSettings(current, patch))
		return
	}
	a.syncRadio(r.Context(), next)
	http.Redirect(w, r, "/settings?saved=1", http.StatusSeeOther)
}

// draftSettings shows a rejected save. Stored settings stay as they are,
// and the boxes keep what was typed.
func draftSettings(current, patch map[string]string) map[string]string {
	shown := make(map[string]string, len(current))
	for key, value := range current {
		shown[key] = value
	}
	known := map[string]bool{}
	for _, field := range settings.Schema {
		known[field.Key] = true
	}
	for key, value := range patch {
		if known[key] {
			shown[key] = value
		}
	}
	return shown
}

func (a *app) settingsGet(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireSession(w, r, local); !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Settings could not be read."})
		return
	}
	writeJSON(w, http.StatusOK, current)
}

func (a *app) settingsPut(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, true); !ok {
		return
	}
	patch, err := readStringMap(r)
	if err != nil {
		writeJSON(w, statusOf(err), map[string]string{"error": "The settings could not be read."})
		return
	}
	next, err := a.st.Apply(r.Context(), patch)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": cleanErr(err)})
		return
	}
	a.syncRadio(r.Context(), next)
	writeJSON(w, http.StatusOK, next)
}

func (a *app) syncRadio(ctx context.Context, current map[string]string) {
	if a.radio == nil {
		return
	}
	if err := a.radio.Sync(ctx, current); err != nil {
		log.Printf("crossbeam: %s", cleanErr(err))
	}
}

func (a *app) composePage(w http.ResponseWriter, r *http.Request, local bool, view page) {
	csrf, ok := a.requireSession(w, r, local)
	if !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		http.Error(w, "Settings could not be read.", http.StatusInternalServerError)
		return
	}
	view.Station = stationName(current)
	view.Authed = true
	view.CSRF = csrf
	view.Kind = "compose"
	view.Version = a.version
	if view.Title == "" {
		view.Title = "Compose"
	}
	status := http.StatusOK
	if view.Error != "" {
		status = http.StatusBadRequest
	}
	a.render(w, status, view)
}

func (a *app) composeGet(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireSession(w, r, local); !ok {
		return
	}
	view := page{Kind: "compose", Title: "Compose"}
	raw := strings.TrimSpace(r.URL.Query().Get("row"))
	if raw == "" {
		a.composePage(w, r, local, view)
		return
	}
	rowID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || rowID <= 0 {
		http.NotFound(w, r)
		return
	}
	saved, err := a.st.Article(r.Context(), rowID)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, cleanErr(err), http.StatusInternalServerError)
		return
	}
	view.Title = "Edit"
	view.RowID = saved.RowID
	view.ArtTitle = saved.Article.Title
	view.Author = saved.Article.Author
	view.ArtID = saved.Article.ID
	view.Created = saved.Article.Created.Format(time.RFC3339)
	view.Body = saved.Article.Body
	a.composePage(w, r, local, view)
}

func (a *app) composePost(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, false); !ok {
		return
	}
	view := page{
		ArtTitle: lastValue(r, "title"),
		Author:   lastValue(r, "author"),
		ArtID:    lastValue(r, "id"),
		Created:  lastValue(r, "created"),
		Body:     lastValue(r, "body"),
	}
	if raw := lastValue(r, "row_id"); raw != "" && raw != "0" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 0 {
			view.Error = "The article row is not valid."
			a.composePage(w, r, local, view)
			return
		}
		view.RowID = id
	}
	in := store.ArticleIn{
		RowID:   view.RowID,
		ID:      view.ArtID,
		Title:   view.ArtTitle,
		Author:  view.Author,
		Created: view.Created,
		Body:    view.Body,
		Now:     time.Now(),
	}
	if lastValue(r, "action") == "save" {
		saved, err := a.st.SaveArticle(r.Context(), in)
		if err != nil {
			view.Error = cleanErr(err)
			a.composePage(w, r, local, view)
			return
		}
		http.Redirect(w, r, "/bulletins/"+strconv.FormatInt(saved.RowID, 10), http.StatusSeeOther)
		return
	}
	preview, packet, micron, err := a.renderArticle(r, in)
	if err != nil {
		view.Error = cleanErr(err)
		a.composePage(w, r, local, view)
		return
	}
	view.ArtTitle = preview.Title
	view.Author = preview.Author
	view.ArtID = preview.ID
	view.Created = preview.Created.Format(time.RFC3339)
	view.Body = preview.Body
	view.Packet = packet
	view.Micron = micron
	a.composePage(w, r, local, view)
}

func needsCallsign(current map[string]string) bool {
	return strings.TrimSpace(current[settings.KeyCallsign]) == ""
}

func (a *app) articlesPage(w http.ResponseWriter, r *http.Request, local bool) {
	csrf, ok := a.requireSession(w, r, local)
	if !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		http.Error(w, "Settings could not be read.", http.StatusInternalServerError)
		return
	}
	list, err := a.st.ListArticleBlurbs(r.Context())
	if err != nil {
		http.Error(w, cleanErr(err), http.StatusInternalServerError)
		return
	}
	show, quiet := radioPending(current)
	view := page{
		Title: "Bulletins", Station: stationName(current), Authed: true, CSRF: csrf,
		Kind: "articles", Version: a.version, Starting: needsCallsign(current),
		Start:     a.startGuide(r.Context(), current, show),
		RadioNext: show, RadioQuiet: quiet, WizardOffer: a.wizardOffer(r, current),
	}
	for _, item := range list {
		view.Articles = append(view.Articles, articleView{
			RowID: item.RowID, Title: item.Article.Title, Author: item.Article.Author,
			Created: item.Article.Created.Format(time.RFC3339), When: boardTime(item.Article.Created),
			ID: item.Article.ID, Excerpt: cardExcerpt(item.Excerpt),
		})
	}
	if days := olderDays(r); days >= 1 {
		rows, err := a.st.ListArticles(r.Context())
		if err != nil {
			http.Error(w, cleanErr(err), http.StatusInternalServerError)
			return
		}
		view.OlderDays = days
		for _, row := range store.OlderThan(rows, time.Now(), days) {
			view.Older = append(view.Older, articleView{
				RowID: row.RowID, Title: row.Article.Title, Author: row.Article.Author,
				Created: row.Article.Created.Format(time.RFC3339), When: boardTime(row.Article.Created),
				ID: row.Article.ID,
			})
		}
	}
	a.render(w, http.StatusOK, view)
}

func (a *app) redirectSignedIn(w http.ResponseWriter, r *http.Request, local bool, dest string) {
	if _, ok := a.requireSession(w, r, local); !ok {
		return
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

func (a *app) articlePage(w http.ResponseWriter, r *http.Request, local bool) {
	csrf, ok := a.requireSession(w, r, local)
	if !ok {
		return
	}
	rowID, err := rowFromPath(r.URL.Path, "/bulletins/")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	saved, err := a.st.Article(r.Context(), rowID)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, cleanErr(err), http.StatusInternalServerError)
		return
	}
	packet, err := saved.Article.RenderPacket()
	if err != nil {
		http.Error(w, cleanErr(err), http.StatusInternalServerError)
		return
	}
	micron, err := saved.Article.RenderMicron()
	if err != nil {
		http.Error(w, cleanErr(err), http.StatusInternalServerError)
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		http.Error(w, "Settings could not be read.", http.StatusInternalServerError)
		return
	}
	a.render(w, http.StatusOK, page{
		Title: saved.Article.Title, Station: stationName(current), Authed: true, CSRF: csrf,
		Kind: "bulletin", Version: a.version,
		RowID: saved.RowID, ArtTitle: saved.Article.Title,
		Author: saved.Article.Author, ArtID: saved.Article.ID,
		Created: saved.Article.Created.Format(time.RFC3339), When: boardTime(saved.Article.Created),
		Body: saved.Article.Body, Packet: packet, Micron: micron,
	})
}

func boardTime(t time.Time) string {
	return t.UTC().Format("2 Jan 2006 15:04 UTC")
}

func cardExcerpt(raw string) string {
	raw = strings.Join(strings.Fields(raw), " ")
	const max = 140
	if raw == "" || utf8.RuneCountInString(raw) <= max {
		return raw
	}
	i, n := 0, 0
	for i < len(raw) && n < max {
		_, size := utf8.DecodeRuneInString(raw[i:])
		i += size
		n++
	}
	cut := raw[:i]
	if sp := strings.LastIndex(cut, " "); sp > 80 {
		cut = cut[:sp]
	}
	return strings.TrimSpace(cut) + "…"
}

func (a *app) preview(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, true); !ok {
		return
	}
	in, err := a.articleIn(r, 0)
	if err != nil {
		writeJSON(w, statusOf(err), map[string]string{"error": "The article could not be read."})
		return
	}
	preview, packet, micron, err := a.renderArticle(r, in)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": cleanErr(err)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"created": preview.Created.Format(time.RFC3339),
		"packet":  packet,
		"micron":  micron,
	})
}

func (a *app) articlesPost(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, true); !ok {
		return
	}
	in, err := a.articleIn(r, 0)
	if err != nil {
		writeJSON(w, statusOf(err), map[string]string{"error": "The article could not be read."})
		return
	}
	a.writeSaved(w, r, in)
}

func (a *app) articlesGet(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireSession(w, r, local); !ok {
		return
	}
	list, err := a.st.ListArticles(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": cleanErr(err)})
		return
	}
	type row struct {
		RowID   int64  `json:"row_id"`
		ID      string `json:"id"`
		Title   string `json:"title"`
		Author  string `json:"author"`
		Created string `json:"created"`
	}
	out := make([]row, 0, len(list))
	for _, item := range list {
		out = append(out, row{
			RowID: item.RowID, ID: item.Article.ID, Title: item.Article.Title,
			Author: item.Article.Author, Created: item.Article.Created.Format(time.RFC3339),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"articles": out})
}

func (a *app) articleOne(w http.ResponseWriter, r *http.Request, local bool) {
	if r.Method == http.MethodPut {
		if _, ok := a.requireChange(w, r, local, true); !ok {
			return
		}
	} else if _, ok := a.requireSession(w, r, local); !ok {
		return
	}
	rowID, err := rowFromPath(r.URL.Path, "/api/articles/")
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "article not found"})
		return
	}
	if r.Method == http.MethodPut {
		in, err := a.articleIn(r, rowID)
		if err != nil {
			writeJSON(w, statusOf(err), map[string]string{"error": "The article could not be read."})
			return
		}
		a.writeSaved(w, r, in)
		return
	}
	saved, err := a.st.Article(r.Context(), rowID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "article not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": cleanErr(err)})
		return
	}
	packet, micron, err := renderPair(saved.Article)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": cleanErr(err)})
		return
	}
	writeJSON(w, http.StatusOK, savedJSON(saved, packet, micron))
}

func (a *app) writeSaved(w http.ResponseWriter, r *http.Request, in store.ArticleIn) {
	saved, err := a.st.SaveArticle(r.Context(), in)
	if errors.Is(err, store.ErrDuplicateID{}) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "article not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": cleanErr(err)})
		return
	}
	packet, micron, err := renderPair(saved.Article)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": cleanErr(err)})
		return
	}
	writeJSON(w, http.StatusOK, savedJSON(saved, packet, micron))
}

func (a *app) status(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireSession(w, r, local); !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Settings could not be read."})
		return
	}
	body := map[string]any{
		"version":     a.version,
		"listen":      a.listen,
		"public":      current[settings.KeyPublic] == "true",
		"url":         a.url,
		"cert_sha256": a.sha,
	}
	// The setup code goes only to the local socket, never to a browser.
	if local {
		if code := a.activeSetupCode(r.Context()); code != "" {
			body["setup_code"] = code
		}
	}
	writeJSON(w, http.StatusOK, body)
}

func (a *app) sessionStatus(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireSession(w, r, local); !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) renderArticle(r *http.Request, in store.ArticleIn) (article.Article, string, string, error) {
	prepared, err := a.st.Prepare(r.Context(), in)
	if err != nil {
		return article.Article{}, "", "", err
	}
	packet, micron, err := renderPair(prepared)
	if err != nil {
		return article.Article{}, "", "", err
	}
	return prepared, packet, micron, nil
}

func (a *app) articleIn(r *http.Request, rowID int64) (store.ArticleIn, error) {
	var body struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Author  string `json:"author"`
		Created string `json:"created"`
		Body    string `json:"body"`
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&body); err != nil {
		return store.ArticleIn{}, err
	}
	return store.ArticleIn{
		RowID: rowID, ID: body.ID, Title: body.Title, Author: body.Author,
		Created: body.Created, Body: body.Body, Now: time.Now(),
	}, nil
}

func (a *app) render(w http.ResponseWriter, status int, view page) {
	view.Callsign = a.savedCallsign()
	view.Sessions = a.sessionLines()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = a.tmpl.ExecuteTemplate(w, "page", view)
}

// savedCallsign is the station callsign already stored. An empty result
// leaves Crossbeam in the header.
func (a *app) savedCallsign() string {
	current, err := a.st.Settings(context.Background())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(current[settings.KeyCallsign])
}

func (a *app) badForm(w http.ResponseWriter, err error) {
	if tooLarge(err) {
		http.Error(w, "request body is too large", http.StatusRequestEntityTooLarge)
		return
	}
	http.Error(w, "The form could not be read.", http.StatusBadRequest)
}

func renderPair(item article.Article) (string, string, error) {
	packet, err := item.RenderPacket()
	if err != nil {
		return "", "", err
	}
	micron, err := item.RenderMicron()
	if err != nil {
		return "", "", err
	}
	return packet, micron, nil
}

func savedJSON(saved store.SavedArticle, packet, micron string) map[string]any {
	return map[string]any{
		"row_id":  saved.RowID,
		"id":      saved.Article.ID,
		"title":   saved.Article.Title,
		"author":  saved.Article.Author,
		"created": saved.Article.Created.Format(time.RFC3339),
		"body":    saved.Article.Body,
		"packet":  packet,
		"micron":  micron,
	}
}

func (a *app) fieldViews(ctx context.Context, current map[string]string) []fieldView {
	return a.fieldViewsFor(ctx, current, devices.Mark(a.listPorts(), current))
}

func (a *app) fieldViewsFor(ctx context.Context, current map[string]string, ports []devices.Port) []fieldView {
	out := make([]fieldView, 0, len(settings.Schema))
	for _, field := range settings.Schema {
		kind := "line"
		switch field.Kind {
		case settings.KindBool:
			kind = "bool"
		case settings.KindListen:
			kind = "listen"
		}
		out = append(out, fieldView{
			Key:         field.Key,
			RestartNote: restartNote(field.Key, current),
			URLWarning:  fieldWarning(field.Key, current),
			Label:       field.Label,
			Example:     field.Example,
			Help:        field.Help,
			Value:       current[field.Key],
			Kind:        kind,
			Options:     radioOptions(ctx, field.Key, current, ports),
		})
	}
	return out
}

func radioOptions(ctx context.Context, key string, current map[string]string, ports []devices.Port) []optionView {
	switch key {
	case settings.KeyRadioModel:
		opts := []optionView{{Value: "", Label: "Off"}}
		models, err := radio.Models(ctx)
		if err == nil {
			for _, model := range models {
				opts = append(opts, optionView{Value: model.ID, Label: model.Label})
			}
		}
		return ensureOption(opts, current[key], current[key])
	case settings.KeyRadioDevice:
		// Hamlib is given the stable by-id name, so a port without one
		// is not offered.
		opts := []optionView{{Value: "", Label: "None"}}
		for _, p := range ports {
			if p.ByID != "" {
				opts = append(opts, optionView{Value: p.ByID, Label: devices.Describe(p)})
			}
		}
		return ensureOption(opts, current[key], deviceLabel(current[key]))
	case settings.KeyMesh:
		// A saved /dev/ttyACM0 keeps its spelling when the same port also
		// has a by-id name, so opening the page does not change it.
		opts := []optionView{{Value: "", Label: "None"}}
		for _, p := range ports {
			value := p.Path
			if devices.Matches(p, current[key]) {
				value = current[key]
			}
			opts = append(opts, optionView{Value: value, Label: devices.Describe(p)})
		}
		return ensureOption(opts, current[key], deviceLabel(current[key]))
	case settings.KeyAIBackend:
		opts := []optionView{
			{Value: settings.AIBackendOllama, Label: "Ollama"},
			{Value: settings.AIBackendOpenAI, Label: "OpenAI-compatible (Open WebUI, LM Studio, llama.cpp)"},
		}
		return ensureOption(opts, current[key], current[key])
	case settings.KeyRadioMode:
		opts := []optionView{
			{Value: "FM", Label: "FM"},
			{Value: "USB", Label: "USB"},
			{Value: "LSB", Label: "LSB"},
			{Value: "AM", Label: "AM"},
		}
		return ensureOption(opts, current[key], current[key])
	default:
		return nil
	}
}

func ensureOption(opts []optionView, value, label string) []optionView {
	if value == "" {
		return opts
	}
	for _, opt := range opts {
		if opt.Value == value {
			return opts
		}
	}
	if label == "" {
		label = value
	}
	return append(opts, optionView{Value: value, Label: label})
}

func deviceLabel(device string) string {
	device = strings.TrimSpace(device)
	if device == "" {
		return ""
	}
	if i := strings.LastIndex(device, "/"); i >= 0 && i < len(device)-1 {
		return device[i+1:]
	}
	return device
}

func stationName(current map[string]string) string {
	if current[settings.KeyName] == "" {
		return "Crossbeam"
	}
	return current[settings.KeyName]
}

func lastValue(r *http.Request, name string) string {
	values := r.PostForm[name]
	if len(values) == 0 {
		return ""
	}
	return values[len(values)-1]
}

func rowFromPath(path, prefix string) (int64, error) {
	raw := strings.TrimPrefix(path, prefix)
	if raw == "" || strings.Contains(raw, "/") {
		return 0, errors.New("not found")
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("not found")
	}
	return id, nil
}

func readStringMap(r *http.Request) (map[string]string, error) {
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody+1))
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(raw))
	for key, value := range raw {
		var text string
		if err := json.Unmarshal(value, &text); err != nil {
			return nil, errors.New("settings must be strings")
		}
		out[key] = text
	}
	return out, nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func cleanErr(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if !safeClientErr(text) {
		return "The change was rejected."
	}
	return text
}

func safeClientErr(text string) bool {
	if text == "" || len(text) > 300 || strings.ContainsAny(text, "\r\n") {
		return false
	}
	lower := strings.ToLower(text)
	for _, bad := range []string{"sqlite", "password_hash", ".db", "token_hash", "/home/", "/var/"} {
		if strings.Contains(lower, bad) {
			return false
		}
	}
	return true
}

func tooLarge(err error) bool {
	var max *http.MaxBytesError
	if errors.As(err, &max) {
		return true
	}
	return err != nil && strings.Contains(err.Error(), "request body too large")
}

func statusOf(err error) int {
	if tooLarge(err) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}
