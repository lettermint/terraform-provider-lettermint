package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/lettermint/lettermint-go/v3"
)

const (
	testTeamRoleID        = "00000000-0000-4000-8000-000000000101"
	testTeamReplacementID = "00000000-0000-4000-8000-000000000102"
	testTeamMemberRoleID  = "00000000-0000-4000-8000-000000000103"
	testTeamInviteID      = "00000000-0000-4000-8000-000000000201"
	testTeamUserID        = "00000000-0000-4000-8000-000000000301"
)

type teamAPICall struct {
	method string
	path   string
	query  string
	body   map[string]any
}

type teamAPIResponse struct {
	status int
	body   string
}

func teamOK(body string) teamAPIResponse { return teamAPIResponse{status: http.StatusOK, body: body} }
func teamCreated(body string) teamAPIResponse {
	return teamAPIResponse{status: http.StatusCreated, body: body}
}
func teamNotFound() teamAPIResponse {
	return teamAPIResponse{status: http.StatusNotFound, body: `{"message":"Not found."}`}
}

// teamAccessTestClient returns a client whose API answers each request with the
// next response, and records the requests it receives. A request after the last
// response fails the test.
func teamAccessTestClient(t *testing.T, responses ...teamAPIResponse) (*clientData, *[]teamAPICall) {
	t.Helper()

	calls := &[]teamAPICall{}
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		call := teamAPICall{method: request.Method, path: request.URL.EscapedPath(), query: request.URL.RawQuery}
		if request.Body != nil {
			raw, _ := io.ReadAll(request.Body)
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &call.body); err != nil {
					t.Errorf("decode body %q: %v", raw, err)
				}
			}
		}
		*calls = append(*calls, call)
		if len(*calls) > len(responses) {
			t.Fatalf("unexpected request %s %s?%s", call.method, call.path, call.query)
		}
		response := responses[len(*calls)-1]
		return &http.Response{
			StatusCode: response.status,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(response.body)),
			Request:    request,
		}, nil
	})}

	api, err := lettermint.New(lettermint.WithTeamToken("team-secret"), lettermint.WithBaseURL("https://api.example.test/v1"), lettermint.WithHTTPClient(client))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return &clientData{Client: api}, calls
}

func resourceSchemaOf(t *testing.T, underTest resource.Resource) resource.SchemaResponse {
	t.Helper()

	var response resource.SchemaResponse
	underTest.Schema(context.Background(), resource.SchemaRequest{}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics = %v", response.Diagnostics)
	}
	return response
}

func expectCalls(t *testing.T, calls []teamAPICall, want ...string) {
	t.Helper()

	if len(calls) != len(want) {
		t.Fatalf("calls = %#v, want %v", calls, want)
	}
	for index, call := range calls {
		got := call.method + " " + call.path
		if call.query != "" {
			got += "?" + call.query
		}
		if got != want[index] {
			t.Errorf("call %d = %q, want %q", index, got, want[index])
		}
	}
}
