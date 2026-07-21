package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
)

func TestParseRules(t *testing.T) {
	csvData := `source_host,match_type,source_path_or_regex,target_url_format,status_code,weight
example.com,exact,/old-path,https://new-site.com/new-path,301,10
example.com,regex,^/blog/(.*),https://blog.example.com/$1,302,20
# This is a comment
another.com,exact,/,https://another-site.com,301,5
invalid-line
short,line,1,2,3
`
	reader := strings.NewReader(csvData)
	rules, count, err := parseRules(reader, "test.csv")

	if err != nil {
		t.Fatalf("parseRules failed: %v", err)
	}

	if count != 3 {
		t.Errorf("Expected 3 rules, got %d", count)
	}

	if len(rules) != 2 {
		t.Errorf("Expected rules for 2 hosts, got %d", len(rules))
	}

	// Check example.com rules
	exampleRules, ok := rules["example.com"]
	if !ok {
		t.Fatal("Expected rules for example.com")
	}
	if len(exampleRules) != 2 {
		t.Errorf("Expected 2 rules for example.com, got %d", len(exampleRules))
	}

	// Check exact match rule
	foundExact := false
	for _, r := range exampleRules {
		if r.MatchType == "exact" && r.SourcePathOrRegex == "/old-path" {
			foundExact = true
			if r.TargetURLFormat != "https://new-site.com/new-path" {
				t.Errorf("Wrong TargetURLFormat: %s", r.TargetURLFormat)
			}
			if r.StatusCode != 301 {
				t.Errorf("Wrong StatusCode: %d", r.StatusCode)
			}
			if r.Weight != 10 {
				t.Errorf("Wrong Weight: %d", r.Weight)
			}
		}
	}
	if !foundExact {
		t.Error("Did not find expected exact rule for example.com")
	}

	// Check regex match rule
	foundRegex := false
	for _, r := range exampleRules {
		if r.MatchType == "regex" && r.SourcePathOrRegex == "^/blog/(.*)" {
			foundRegex = true
			if r.Regex == nil {
				t.Error("Regex should not be nil for regex match type")
			} else if !r.Regex.MatchString("/blog/my-post") {
				t.Errorf("Regex did not match expected path")
			}
		}
	}
	if !foundRegex {
		t.Error("Did not find expected regex rule for example.com")
	}
}

func TestRedirectHandler(t *testing.T) {
	// Setup test data
	csvData := `source_host,match_type,source_path_or_regex,target_url_format,status_code,weight
example.com,exact,/old,https://new.com/new,301,10
example.com,exact,/query?a=b,https://new.com/query,302,20
example.com,regex,^/user/(.*),https://profile.com/$1,301,5
regex.com,regex,^/v1/(.*),https://api.com/v2/$1,302,10
wildcard.com,regex,.*,https://catchall.com$path,301,1
weight.com,exact,/compete,https://high-weight.com,301,100
weight.com,exact,/compete,https://low-weight.com,301,10
query.com,exact,/search?q=test,https://exact-query.com,301,10
query.com,regex,^/search.*,https://regex-query.com,301,5
`
	reader := strings.NewReader(csvData)
	rules, _, err := parseRules(reader, "test.csv")
	if err != nil {
		t.Fatalf("Failed to parse rules: %v", err)
	}

	// Sort rules by weight as main.go does in loadRules
	for host := range rules {
		sort.Slice(rules[host], func(i, j int) bool {
			return rules[host][i].Weight > rules[host][j].Weight
		})
	}

	// Set the global redirectMap
	mapMutex.Lock()
	redirectMap = rules
	mapMutex.Unlock()

	tests := []struct {
		name           string
		host           string
		requestURI     string
		expectedStatus int
		expectedTarget string
	}{
		{
			name:           "Exact Match",
			host:           "example.com",
			requestURI:     "/old",
			expectedStatus: http.StatusMovedPermanently,
			expectedTarget: "https://new.com/new",
		},
		{
			name:           "Exact Match with Query",
			host:           "example.com",
			requestURI:     "/query?a=b",
			expectedStatus: http.StatusFound,
			expectedTarget: "https://new.com/query",
		},
		{
			name:           "Regex Match with Capture",
			host:           "example.com",
			requestURI:     "/user/jdoe",
			expectedStatus: http.StatusMovedPermanently,
			expectedTarget: "https://profile.com/jdoe",
		},
		{
			name:           "Regex Match with Capture 2",
			host:           "regex.com",
			requestURI:     "/v1/resource",
			expectedStatus: http.StatusFound,
			expectedTarget: "https://api.com/v2/resource",
		},
		{
			name:           "Wildcard with $path",
			host:           "wildcard.com",
			requestURI:     "/some/deep/path",
			expectedStatus: http.StatusMovedPermanently,
			expectedTarget: "https://catchall.com/some/deep/path",
		},
		{
			name:           "Weighting: Highest Weight Wins",
			host:           "weight.com",
			requestURI:     "/compete",
			expectedStatus: http.StatusMovedPermanently,
			expectedTarget: "https://high-weight.com",
		},
		{
			name:           "Query: Exact Match Wins Over Regex",
			host:           "query.com",
			requestURI:     "/search?q=test",
			expectedStatus: http.StatusMovedPermanently,
			expectedTarget: "https://exact-query.com",
		},
		{
			name:           "Query: Fallback to Regex",
			host:           "query.com",
			requestURI:     "/search?q=other",
			expectedStatus: http.StatusMovedPermanently,
			expectedTarget: "https://regex-query.com",
		},
		{
			name:           "No Match",
			host:           "example.com",
			requestURI:     "/not-found",
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "Unknown Host",
			host:           "unknown.com",
			requestURI:     "/",
			expectedStatus: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", "http://"+tt.host+tt.requestURI, nil)
			// Manually set RequestURI because NewRequest parses it into URL struct
			// and redirectHandler uses r.RequestURI
			req.RequestURI = tt.requestURI
			
			rr := httptest.NewRecorder()
			handler := http.HandlerFunc(redirectHandler)
			handler.ServeHTTP(rr, req)

			if rr.Code != tt.expectedStatus {
				t.Errorf("handler returned wrong status code: got %v want %v", rr.Code, tt.expectedStatus)
			}

			if tt.expectedTarget != "" {
				location := rr.Header().Get("Location")
				if location != tt.expectedTarget {
					t.Errorf("handler returned wrong location: got %v want %v", location, tt.expectedTarget)
				}
			}
		})
	}
}

func TestHealthCheckHandler(t *testing.T) {
	// Setup test data
	mapMutex.Lock()
	redirectMap = map[string][]Redirect{
		"host1.com": {
			{SourceHost: "host1.com", Weight: 10},
			{SourceHost: "host1.com", Weight: 5},
		},
		"host2.com": {
			{SourceHost: "host2.com", Weight: 10},
		},
	}
	mapMutex.Unlock()

	req, err := http.NewRequest("GET", "/healthz", nil)
	if err != nil {
		t.Fatal(err)
	}

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(healthCheckHandler)
	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusOK {
		t.Errorf("handler returned wrong status code: got %v want %v", status, http.StatusOK)
	}

	expected := `{"status":"ok","domains":2,"redirects":3}`
	if strings.TrimSpace(rr.Body.String()) != expected {
		t.Errorf("handler returned unexpected body: got %v want %v", rr.Body.String(), expected)
	}
}

func TestMultiHopRedirects(t *testing.T) {
	// Setup test data for multi-hop
	csvData := `source_host,match_type,source_path_or_regex,target_url_format,status_code,weight
hop1.com,exact,/start,http://hop2.com/middle,302,10
hop2.com,exact,/middle,https://final.com/end,301,10
loop1.com,exact,/a,http://loop1.com/b,302,10
loop1.com,exact,/b,http://loop1.com/a,302,10
mixed.com,regex,^/old/(.*),http://hop1.com/start,302,10
`
	reader := strings.NewReader(csvData)
	rules, _, err := parseRules(reader, "multihop.csv")
	if err != nil {
		t.Fatalf("Failed to parse rules: %v", err)
	}

	// Set the global redirectMap
	mapMutex.Lock()
	redirectMap = rules
	mapMutex.Unlock()

	tests := []struct {
		name           string
		host           string
		requestURI     string
		expectedStatus int
		expectedTarget string
		expectedHops   int
	}{
		{
			name:           "Two-Hop Resolution",
			host:           "hop1.com",
			requestURI:     "/start",
			expectedStatus: http.StatusMovedPermanently, // hop2.com rule is 301
			expectedTarget: "https://final.com/end",
			expectedHops:   2,
		},
		{
			name:           "Mixed Regex and Multi-Hop",
			host:           "mixed.com",
			requestURI:     "/old/anything",
			expectedStatus: http.StatusMovedPermanently,
			expectedTarget: "https://final.com/end",
			expectedHops:   3, // mixed -> hop1 -> hop2
		},
		{
			name:           "Infinite Loop Prevention",
			host:           "loop1.com",
			requestURI:     "/a",
			expectedStatus: http.StatusFound,
			expectedTarget: "http://loop1.com/b", // Should stop after maxHops
			// We don't strictly check target here since it depends on maxHops parity, 
			// but we check it doesn't crash and returns a valid redirect.
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", "http://"+tt.host+tt.requestURI, nil)
			req.RequestURI = tt.requestURI
			
			rr := httptest.NewRecorder()
			handler := http.HandlerFunc(redirectHandler)
			handler.ServeHTTP(rr, req)

			if rr.Code != tt.expectedStatus {
				t.Errorf("handler returned wrong status code: got %v want %v", rr.Code, tt.expectedStatus)
			}

			if tt.expectedTarget != "" && rr.Header().Get("Location") != tt.expectedTarget {
				t.Errorf("handler returned wrong location: got %v want %v", rr.Header().Get("Location"), tt.expectedTarget)
			}
		})
	}
}

func TestRedirectLogging(t *testing.T) {
	csvData := `source_host,match_type,source_path_or_regex,target_url_format,status_code,weight
example.com,exact,/test,https://destination.com,301,10
`
	reader := strings.NewReader(csvData)
	rules, _, err := parseRules(reader, "test.csv")
	if err != nil {
		t.Fatalf("Failed to parse rules: %v", err)
	}

	mapMutex.Lock()
	redirectMap = rules
	mapMutex.Unlock()

	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	req, _ := http.NewRequest("GET", "http://example.com/test", nil)
	req.RequestURI = "/test"
	req.Header.Set("Referer", "https://referrer.example.com/source")
	req.Header.Set("User-Agent", "TestAgent/1.0")

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(redirectHandler)
	handler.ServeHTTP(rr, req)

	logOutput := buf.String()

	var logData map[string]interface{}
	startIdx := strings.Index(logOutput, "{")
	endIdx := strings.LastIndex(logOutput, "}")
	if startIdx == -1 || endIdx == -1 || endIdx < startIdx {
		t.Fatalf("Expected JSON log output, got: %s", logOutput)
	}

	if err := json.Unmarshal([]byte(logOutput[startIdx:endIdx+1]), &logData); err != nil {
		t.Fatalf("Failed to unmarshal log JSON: %v", err)
	}

	if logData["referer"] != "https://referrer.example.com/source" {
		t.Errorf("Expected referer 'https://referrer.example.com/source', got '%v'", logData["referer"])
	}

	if logData["user_agent"] != "TestAgent/1.0" {
		t.Errorf("Expected user_agent 'TestAgent/1.0', got '%v'", logData["user_agent"])
	}
}

