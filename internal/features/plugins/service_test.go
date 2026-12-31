package plugins

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type registryTransport func(*http.Request) (*http.Response, error)

func (f registryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestRegistryHidesPluginsWithoutPlatformArtifact(t *testing.T) {
	body := fmt.Sprintf(`{"schema_version":"1.0","plugins":[
		{"id":"other-os","artifacts":[{"os":"other","arch":"any"}]},
		{"id":"native","artifacts":[{"os":%q,"arch":%q}]},
		{"id":"other-arch","artifacts":[{"os":"any","arch":"other"}]},
		{"id":"empty","artifacts":[]},
		{"id":"portable","artifacts":[{"os":"any","arch":"any"}]}
	]}`, runtime.GOOS, runtime.GOARCH)
	s, err := NewPluginService("1.0.0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.httpClient.Transport = registryTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	registry, err := s.Registry(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := registry.Plugins
	if len(got) != 2 || got[0].ID != "native" || got[1].ID != "portable" {
		t.Fatalf("unexpected visible plugins: %+v", got)
	}
	if _, err := s.Install(t.Context(), "other-os"); err == nil || !strings.Contains(err.Error(), "no artifact") {
		t.Fatalf("direct install should reject a platform mismatch, got %v", err)
	}
}

func TestInstallReservesTaskDuringRegistryFetch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	var requests atomic.Int32
	s := &PluginService{
		registryURL:  "https://registry.example/catalog.json",
		installTasks: make(map[string]*installTaskState),
		httpClient: &http.Client{Transport: registryTransport(func(req *http.Request) (*http.Response, error) {
			if requests.Add(1) == 1 {
				close(started)
			}
			<-req.Context().Done()
			return nil, req.Context().Err()
		})},
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.Install(ctx, "example")
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("registry fetch never started")
	}
	task, err := s.Install(ctx, "example")
	if err != nil || task.Status != InstallQueued || requests.Load() != 1 {
		t.Fatalf("second install = %+v, %v, requests = %d", task, err, requests.Load())
	}
	task, err = s.StopInstall("example")
	if err != nil || task.Status != InstallCanceled {
		t.Fatalf("stop = %+v, %v", task, err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("registry fetch returned %v", err)
		}
	case <-ctx.Done():
		t.Fatal("registry fetch was not canceled")
	}
	if task, _ = s.InstallStatus("example"); task.Status != InstallCanceled {
		t.Fatalf("final task = %+v", task)
	}
}

func TestCanceledInstallCannotUpdateReplacementTask(t *testing.T) {
	old := &installTaskState{task: InstallTask{Status: InstallCanceled}}
	current := &installTaskState{task: InstallTask{Status: InstallQueued}}
	s := &PluginService{installTasks: map[string]*installTaskState{"example": old}}

	s.updateInstallTask("example", old, InstallTask{Status: InstallDownloading})
	if old.task.Status != InstallCanceled {
		t.Fatal("progress overwrote canceled task")
	}
	s.installTasks["example"] = current
	s.updateInstallTask("example", old, InstallTask{Status: InstallFailed})
	if current.task.Status != InstallQueued {
		t.Fatal("old worker overwrote new task")
	}
}
