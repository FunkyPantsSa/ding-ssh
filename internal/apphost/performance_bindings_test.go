package apphost

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"ding-ssh/internal/appdir"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Exercise the same binding registry and JSON argument decoding used by Wails,
// rather than calling the App methods directly as the sampler unit tests do.
func TestPerformanceBindings(t *testing.T) {
	_ = application.New(application.Options{})

	for _, serviceName := range []string{"App", "WebFacade"} {
		t.Run(serviceName, func(t *testing.T) {
			profile := t.TempDir()
			t.Setenv(appdir.EnvDevConfigDir, profile)
			host := testPerformanceApp()
			t.Cleanup(func() { host.performanceSampler().Stop() })

			service := application.NewService(host)
			scope := "application"
			if serviceName == "WebFacade" {
				service = application.NewService(NewWebFacade(host, false))
				scope = "server"
			}
			bindings := application.NewBindings(nil, nil)
			if err := bindings.Add(service); err != nil {
				t.Fatalf("register %s bindings: %v", serviceName, err)
			}

			methods := make(map[string]*application.BoundMethod)
			for _, name := range []string{"GetPerformanceSnapshot", "SetPerformanceMonitoring", "ExportPerformanceDiagnostics"} {
				fqn := "ding-ssh/internal/apphost." + serviceName + "." + name
				method := bindings.Get(&application.CallOptions{MethodName: fqn})
				if method == nil {
					t.Fatalf("missing binding %s", fqn)
				}
				if bindings.GetByID(method.ID) != method {
					t.Fatalf("binding %s cannot be resolved by ID %d", fqn, method.ID)
				}
				methods[name] = method
			}
			if serviceName == "App" {
				// These are the stable IDs called by the generated desktop bindings.
				for name, id := range map[string]uint32{
					"GetPerformanceSnapshot":       1439445443,
					"SetPerformanceMonitoring":     2043922913,
					"ExportPerformanceDiagnostics": 3322404749,
				} {
					if bindings.GetByID(id) != methods[name] {
						t.Errorf("generated desktop ID %d does not resolve %s", id, name)
					}
				}
			}

			call := func(name string, args ...json.RawMessage) any {
				t.Helper()
				result, err := methods[name].Call(context.Background(), args)
				if err != nil {
					t.Fatalf("%s.%s call failed: %v", serviceName, name, err)
				}
				return result
			}
			call("SetPerformanceMonitoring", json.RawMessage("true"), json.RawMessage("1000"), json.RawMessage("false"))
			if !host.performanceEnabled || host.performanceBackground {
				t.Fatalf("monitoring state was not applied through %s binding", serviceName)
			}
			for range 3 {
				snapshot, ok := call("GetPerformanceSnapshot").(map[string]any)
				if !ok || snapshot["scope"] != scope || snapshot["supported"] != true {
					t.Fatalf("unexpected %s snapshot: %#v", serviceName, snapshot)
				}
				if snapshot["backend"] == nil || snapshot["summary"] == nil || snapshot["sampledAt"] == nil {
					t.Fatalf("incomplete %s snapshot: %#v", serviceName, snapshot)
				}
			}
			call("SetPerformanceMonitoring", json.RawMessage("false"), json.RawMessage("2000"), json.RawMessage("false"))
			if host.performanceEnabled || host.performanceBackground {
				t.Fatalf("monitoring did not stop through %s binding", serviceName)
			}

			exported, ok := call("ExportPerformanceDiagnostics").(map[string]any)
			if !ok {
				t.Fatalf("unexpected export response: %#v", exported)
			}
			path, ok := exported["path"].(string)
			if !ok || filepath.Dir(path) != filepath.Join(profile, "logs") {
				t.Fatalf("diagnostics escaped isolated profile: %#v", exported)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var diagnostics map[string]any
			if err := json.Unmarshal(data, &diagnostics); err != nil {
				t.Fatalf("invalid exported JSON: %v", err)
			}
			if diagnostics["scope"] != scope || diagnostics["backend"] == nil {
				t.Fatalf("unexpected diagnostics contents: %#v", diagnostics)
			}
		})
	}
}
