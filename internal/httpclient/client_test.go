package httpclient

import "testing"

func TestBuildURLWithBaseAndPath(t *testing.T) {
	t.Parallel()

	urlValue, err := BuildURL("http://localhost:8080/api", "/v1/health", map[string]string{"debug": "1"})
	if err != nil {
		t.Fatalf("BuildURL returned error: %v", err)
	}

	want := "http://localhost:8080/api/v1/health?debug=1"
	if urlValue != want {
		t.Fatalf("expected %q, got %q", want, urlValue)
	}
}

func TestBuildURLWithAbsolutePath(t *testing.T) {
	t.Parallel()

	urlValue, err := BuildURL("", "https://example.com/users", map[string]string{"limit": "10"})
	if err != nil {
		t.Fatalf("BuildURL returned error: %v", err)
	}

	want := "https://example.com/users?limit=10"
	if urlValue != want {
		t.Fatalf("expected %q, got %q", want, urlValue)
	}
}

func TestBuildURLRequiresBaseForRelativePath(t *testing.T) {
	t.Parallel()

	_, err := BuildURL("", "/users", nil)
	if err == nil {
		t.Fatal("expected an error for empty base URL")
	}
}
