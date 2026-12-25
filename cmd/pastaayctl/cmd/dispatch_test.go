package cmd

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fakeRoundTrip func(*http.Request) (*http.Response, error)

func (f fakeRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestStrikeFlags(t *testing.T) {
	if err := strikeCmd.ParseFlags(nil); err != nil {
		t.Fatal(err)
	}
	for short, name := range map[string]string{"p": "profile", "P": "type", "t": "target"} {
		flag := strikeCmd.Flags().ShorthandLookup(short)
		if flag == nil || flag.Name != name {
			t.Fatalf("-%s must select %s", short, name)
		}
	}
}

func captureDispatch(t *testing.T, status int) *[]string {
	t.Helper()
	prev, url, ttl := http.DefaultTransport, targetURL, strikeTTL
	t.Cleanup(func() { http.DefaultTransport, targetURL, strikeTTL = prev, url, ttl })
	targetURL = "http://engine.test/metrics"
	strikeTTL = 0
	var calls []string
	http.DefaultTransport = fakeRoundTrip(func(r *http.Request) (*http.Response, error) {
		code := http.StatusOK
		if r.Method == http.MethodPost {
			if r.URL.Path != "/chaos/webhook" {
				t.Fatal(r.URL)
			}
			b, err := io.ReadAll(r.Body)
			r.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			calls = append(calls, string(b))
			code = status
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	return &calls
}

func TestRejectedStrikeDoesNotHalt(t *testing.T) {
	calls := captureDispatch(t, 422)
	strikeTTL = time.Millisecond
	if err := dispatch([]byte("invalid")); err == nil || len(*calls) != 1 {
		t.Fatalf("error=%v calls=%v", err, *calls)
	}
}
func TestAcceptedStrikeHaltsOnce(t *testing.T) {
	calls := captureDispatch(t, 200)
	strikeTTL = time.Millisecond
	if err := dispatch([]byte("accepted")); err != nil || len(*calls) != 2 || !strings.Contains((*calls)[1], `"policies": []`) {
		t.Fatalf("error=%v calls=%v", err, *calls)
	}
}
func TestMissingFileDoesNotHalt(t *testing.T) {
	calls := captureDispatch(t, 200)
	old := expHealthURL
	t.Cleanup(func() { expHealthURL = old })
	expHealthURL = "http://app.test/ready"
	if err := runExperiment(runCmd, []string{t.TempDir() + "/missing.yaml"}); err == nil || len(*calls) != 0 {
		t.Fatalf("error=%v calls=%v", err, *calls)
	}
}
func TestNoImplicitBroadcast(t *testing.T) {
	t.Setenv("PASTAAY_REDIS_ADDR", "")
	if executeRedisBroadcast(nil) == nil {
		t.Fatal("missing Redis address accepted")
	}
}
