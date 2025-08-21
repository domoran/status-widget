package main

import (
	_ "embed"
	"encoding/json"
	"github.com/jchv/go-webview2"
	"io"
	"io/ioutil"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"sync"
	"syscall"
)

//go:embed index.html
var htmlContent string

type Settings struct {
	Urls         []string          `json:"urls"`
	WindowWidth  int               `json:"window_width"`
	WindowHeight int               `json:"window_height"`
	CustomJS     string            `json:"custom_js"`
	UrlScripts   map[string]string `json:"url_scripts"`
}

var mu sync.Mutex

func getSettingsPath() string {
	usr, err := user.Current()
	if err != nil {
		println("[DEBUG] user.Current() error:", err.Error())
		return "settings.json"
	}
	path := filepath.Join(usr.HomeDir, "settings.json")
	println("[DEBUG] settings.json path:", path)
	return path
}

func readSettings() (*Settings, error) {
	path := getSettingsPath()
	println("[DEBUG] readSettings from:", path)
	b, err := ioutil.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			println("[DEBUG] settings.json does not exist, returning default")
			return &Settings{Urls: []string{}, WindowWidth: 800, WindowHeight: 600, CustomJS: "", UrlScripts: map[string]string{}}, nil
		}
		println("[DEBUG] readSettings error:", err.Error())
		return nil, err
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		println("[DEBUG] json.Unmarshal error:", err.Error())
		return nil, err
	}
	if s.UrlScripts == nil {
		s.UrlScripts = map[string]string{}
	}
	println("[DEBUG] readSettings loaded:", s.Urls)
	return &s, nil
}

func writeSettings(s *Settings) error {
	path := getSettingsPath()
	println("[DEBUG] writeSettings to:", path)
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		println("[DEBUG] json.MarshalIndent error:", err.Error())
		return err
	}
	err = ioutil.WriteFile(path, b, 0644)
	if err != nil {
		println("[DEBUG] writeSettings WriteFile error:", err.Error())
	} else {
		println("[DEBUG] writeSettings success:", s.Urls)
	}
	return err
}

// Remove old widget.json if exists
func removeOldWidgetFile() {
	usr, err := user.Current()
	if err != nil {
		return
	}
	oldPath := filepath.Join(usr.HomeDir, "widget.json")
	if _, err := os.Stat(oldPath); err == nil {
		os.Remove(oldPath)
		println("[DEBUG] Removed old widget.json")
	}
}

func writeUrls(urls []string) error {
	// writeUrls is obsolete, replaced by writeSettings
	return nil
}

func handleGetUrls(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	mu.Lock()
	defer mu.Unlock()
	s, err := readSettings()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	json.NewEncoder(w).Encode(struct {
		Urls       []string          `json:"urls"`
		CustomJS   string            `json:"custom_js,omitempty"`
		UrlScripts map[string]string `json:"url_scripts,omitempty"`
	}{Urls: s.Urls, CustomJS: s.CustomJS, UrlScripts: s.UrlScripts})
}

// Save per-URL script or global script
func handleSaveScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	mu.Lock()
	defer mu.Unlock()
	s, _ := readSettings()
	var req struct {
		Url    string `json:"url,omitempty"`
		Script string `json:"script"`
		Global bool   `json:"global,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", 400)
		return
	}
	if req.Global {
		s.CustomJS = req.Script
	} else if req.Url != "" {
		if s.UrlScripts == nil {
			s.UrlScripts = map[string]string{}
		}
		s.UrlScripts[req.Url] = req.Script
	}
	writeSettings(s)
	w.WriteHeader(204)
}

func handleAddUrl(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	mu.Lock()
	defer mu.Unlock()
	var req struct {
		Url string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", 400)
		return
	}
	s, _ := readSettings()
	for _, u := range s.Urls {
		if u == req.Url {
			w.WriteHeader(204)
			return
		}
	}
	s.Urls = append(s.Urls, req.Url)
	writeSettings(s)
	w.WriteHeader(204)
}

func handleDeleteUrl(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	mu.Lock()
	defer mu.Unlock()
	var req struct {
		Url string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", 400)
		return
	}
	s, _ := readSettings()
	out := []string{}
	for _, u := range s.Urls {
		if u != req.Url {
			out = append(out, u)
		}
	}
	s.Urls = out
	writeSettings(s)
	w.WriteHeader(204)
}

// This endpoint will be updated later to support custom JS

func setWindowOnTop(hwnd uintptr) {
	// Windows only: set window always on top
	moduser32 := syscall.NewLazyDLL("user32.dll")
	setWindowPos := moduser32.NewProc("SetWindowPos")
	const HWND_TOPMOST = ^uintptr(0) // (HWND)-1
	setWindowPos.Call(hwnd, HWND_TOPMOST, 0, 0, 0, 0, 0x0001|0x0002)
}

func withCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		next(w, r)
	}
}

func main() {
	removeOldWidgetFile()
	go func() {
		http.HandleFunc("/api/urls", withCORS(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusOK)
				return
			}
			switch r.Method {
			case "GET":
				handleGetUrls(w, r)
			case "POST":
				handleAddUrl(w, r)
			case "DELETE":
				handleDeleteUrl(w, r)
			default:
				http.Error(w, "method not allowed", 405)
			}
		}))

		http.HandleFunc("/api/proxy", withCORS(func(w http.ResponseWriter, r *http.Request) {
			target := r.URL.Query().Get("url")
			if target == "" {
				http.Error(w, "missing url parameter", http.StatusBadRequest)
				return
			}

			// Forward the original request
			req, err := http.NewRequest(r.Method, target, r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}

			// Copy headers (important: Accept-Encoding!)
			for name, values := range r.Header {
				for _, value := range values {
					req.Header.Add(name, value)
				}
			}

			// Prevent Go's default client from auto-decompressing
			client := &http.Client{
				Transport: &http.Transport{
					DisableCompression: true, // <-- keep gzip/br intact
				},
			}

			resp, err := client.Do(req)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			defer resp.Body.Close()

			// Copy headers from target -> client
			for name, values := range resp.Header {
				for _, value := range values {
					w.Header().Add(name, value)
				}
			}

			// Add our own CORS headers (again)
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")

			// Set the same status code
			w.WriteHeader(resp.StatusCode)

			// Stream raw body (still compressed if Content-Encoding present)
			io.Copy(w, resp.Body)
		}))

		http.HandleFunc("/api/save_script", withCORS(handleSaveScript))
		http.HandleFunc("/", withCORS(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				w.Header().Set("Content-Type", "text/html")
				w.Write([]byte(htmlContent))
			} else {
				http.NotFound(w, r)
			}
		}))
		println("Listening on 127.0.0.1:41337...")
		http.ListenAndServe("127.0.0.1:41337", nil)
	}()

	s, _ := readSettings()
	w := webview2.New(true)
	defer w.Destroy()
	w.SetTitle("Widget Utility")
	w.SetSize(s.WindowWidth, s.WindowHeight, webview2.HintNone)

	hwnd := w.Window()
	setWindowOnTop(uintptr(hwnd))

	// Save window size on close
	w.Bind("saveWindowSize", func(width, height int) {
		mu.Lock()
		s.WindowWidth = width
		s.WindowHeight = height
		writeSettings(s)
		mu.Unlock()
	})

	encoded := url.PathEscape(htmlContent)
	w.Navigate("data:text/html," + encoded)
	w.Run()
}
