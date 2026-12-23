package api_client

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type pets struct{ PetsAPIService }

func (pets) CreatePet(_ context.Context, pet Pet) (ImplResponse, error) {
	return Response(201, pet), nil
}
func (pets) CreatePets(_ context.Context, p []Pet) (ImplResponse, error) {
	return Response(201, map[string]int{"n": len(p)}), nil
}
func (pets) CreateDog(_ context.Context, d Dog) (ImplResponse, error) { return Response(201, d), nil }
func (pets) GetPet(_ context.Context, id string, status *string, limit *int32) (ImplResponse, error) {
	return Response(200, id), nil
}

var uploadedPath string

type files struct{ FilesAPIService }

func (files) UploadFile(_ context.Context, f *os.File, d *string) (ImplResponse, error) {
	data, err := io.ReadAll(f)
	if err != nil {
		return ImplResponse{}, err
	}
	uploadedPath = f.Name()
	return Response(201, map[string]any{"size": len(data)}), nil
}

func router() http.Handler {
	return NewRouter(ApiHandleFunctions{PetsAPI: pets{}, FilesAPI: files{}})
}

const validPet = `{"id":"7c9e6679-7425-40de-944b-e07fc1f90ae7","name":"Rex","status":"available",
 "address":{"street":"Main","postalCode":"1234 AB"},"email":"a@b.nl","birthDate":"2020-01-31",
 "createdAt":"2020-01-31T10:00:00Z","age":3,"weight":10,"score":1.5,"tags":["aa","bb"],
 "luckyNumbers":[1,9],"nickname":null,"website":"https://example.org","code":"ABC-1",
 "previousAddresses":[{"street":"Old","postalCode":"9999 ZZ"}],"meta":{"note":"hi","rating":5}}`

func patch(t *testing.T, base string, set map[string]any, del ...string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(base), &m); err != nil {
		t.Fatal(err)
	}
	for k, v := range set {
		m[k] = v
	}
	for _, k := range del {
		delete(m, k)
	}
	b, _ := json.Marshal(m)
	return string(b)
}

type problem struct {
	Status int            `json:"status"`
	Errors []ProblemError `json:"errors"`
}

func do(t *testing.T, req *http.Request) (int, string, problem) {
	t.Helper()
	rec := httptest.NewRecorder()
	router().ServeHTTP(rec, req)
	var p problem
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	return rec.Code, rec.Header().Get("Content-Type"), p
}

func post(t *testing.T, path, body string) (int, string, problem) {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return do(t, req)
}

func TestValidBodies(t *testing.T) {
	for name, tc := range map[string]struct{ path, body string }{
		"pet":         {"/v1/pets", validPet},
		"pet minimal": {"/v1/pets", `{"id":"7c9e6679-7425-40de-944b-e07fc1f90ae7","name":"Rex","status":"sold","address":{"street":"M","postalCode":"1234AB"}}`},
		"pets":        {"/v1/pets/batch", "[" + validPet + "]"},
		"dog":         {"/v1/dogs", `{"kind":"dog","breed":"pug"}`},
	} {
		t.Run(name, func(t *testing.T) {
			if code, _, p := post(t, tc.path, tc.body); code != 201 {
				t.Fatalf("got %d %+v", code, p.Errors)
			}
		})
	}
}

func TestInvalidBodies(t *testing.T) {
	cases := map[string]struct {
		path, body string
		locations  []string
	}{
		"enum ref":        {"/v1/pets", patch(t, validPet, map[string]any{"status": "lost"}), []string{"#/status"}},
		"inline enum":     {"/v1/pets", patch(t, validPet, map[string]any{"size": "huge"}), []string{"#/size"}},
		"minLength":       {"/v1/pets", patch(t, validPet, map[string]any{"name": "R"}), []string{"#/name"}},
		"maxLength":       {"/v1/pets", patch(t, validPet, map[string]any{"name": "Rexxxxxxxxx"}), []string{"#/name"}},
		"pattern":         {"/v1/pets", patch(t, validPet, map[string]any{"code": "abc"}), []string{"#/code"}},
		"uuid":            {"/v1/pets", patch(t, validPet, map[string]any{"id": "not-a-uuid"}), []string{"#/id"}},
		"email":           {"/v1/pets", patch(t, validPet, map[string]any{"email": "nope"}), []string{"#/email"}},
		"date":            {"/v1/pets", patch(t, validPet, map[string]any{"birthDate": "2020-02-30"}), []string{"#/birthDate"}},
		"date-time":       {"/v1/pets", patch(t, validPet, map[string]any{"createdAt": "yesterday"}), []string{"#/createdAt"}},
		"uri":             {"/v1/pets", patch(t, validPet, map[string]any{"website": "example"}), []string{"#/website"}},
		"minimum":         {"/v1/pets", patch(t, validPet, map[string]any{"age": -1}), []string{"#/age"}},
		"maximum":         {"/v1/pets", patch(t, validPet, map[string]any{"age": 31}), []string{"#/age"}},
		"exclusive min":   {"/v1/pets", patch(t, validPet, map[string]any{"weight": 0}), []string{"#/weight"}},
		"multipleOf":      {"/v1/pets", patch(t, validPet, map[string]any{"score": 1.2}), []string{"#/score"}},
		"nullable max":    {"/v1/pets", patch(t, validPet, map[string]any{"nickname": "toolong"}), []string{"#/nickname"}},
		"minItems":        {"/v1/pets", patch(t, validPet, map[string]any{"tags": []string{}}), []string{"#/tags"}},
		"maxItems":        {"/v1/pets", patch(t, validPet, map[string]any{"tags": []string{"aa", "bb", "cc", "dd"}}), []string{"#/tags"}},
		"uniqueItems":     {"/v1/pets", patch(t, validPet, map[string]any{"tags": []string{"aa", "aa"}}), []string{"#/tags"}},
		"item rule":       {"/v1/pets", patch(t, validPet, map[string]any{"tags": []string{"aa", "x"}}), []string{"#/tags/1"}},
		"item bound":      {"/v1/pets", patch(t, validPet, map[string]any{"luckyNumbers": []int{1, 10}}), []string{"#/luckyNumbers/1"}},
		"nested pattern":  {"/v1/pets", patch(t, validPet, map[string]any{"address": map[string]any{"street": "M", "postalCode": "0123 AB"}}), []string{"#/address/postalCode"}},
		"nested required": {"/v1/pets", patch(t, validPet, map[string]any{"address": map[string]any{"street": "M"}}), []string{"#/address/postalCode"}},
		"nested no req":   {"/v1/pets", patch(t, validPet, map[string]any{"meta": map[string]any{"rating": 0}}), []string{"#/meta/rating"}},
		"array of models": {"/v1/pets", patch(t, validPet, map[string]any{"previousAddresses": []any{map[string]any{"street": "", "postalCode": "1234 AB"}}}), []string{"#/previousAddresses/street"}},
		"array maxItems":  {"/v1/pets", patch(t, validPet, map[string]any{"previousAddresses": []any{map[string]any{"street": "a", "postalCode": "1234 AB"}, map[string]any{"street": "a", "postalCode": "1234 AB"}, map[string]any{"street": "a", "postalCode": "1234 AB"}}}), []string{"#/previousAddresses"}},
		"required":        {"/v1/pets", patch(t, validPet, nil, "name", "status"), []string{"#/name", "#/status"}},
		"wrong type":      {"/v1/pets", patch(t, validPet, map[string]any{"age": "3"}), []string{"#/age"}},
		"unknown":         {"/v1/pets", patch(t, validPet, map[string]any{"colour": "red"}), []string{"#/colour"}},
		"many at once":    {"/v1/pets", patch(t, validPet, map[string]any{"name": "R", "age": 99, "email": "x"}), []string{"#/name", "#/email", "#/age"}},
		"body minItems":   {"/v1/pets/batch", `[]`, []string{"#"}},
		"body maxItems":   {"/v1/pets/batch", "[" + strings.Repeat(validPet+",", 3) + validPet + "]", []string{"#"}},
		"body item":       {"/v1/pets/batch", "[" + patch(t, validPet, map[string]any{"name": "R"}) + "]", []string{"#/name"}},
		"allOf":           {"/v1/dogs", `{"kind":"d","breed":"toolongbreed"}`, []string{"#/kind", "#/breed"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			code, ct, p := post(t, tc.path, tc.body)
			if code != 400 || ct != "application/problem+json" || p.Status != 400 {
				t.Fatalf("got %d %q %+v", code, ct, p)
			}
			got := map[string]bool{}
			for _, e := range p.Errors {
				if e.In != "body" {
					t.Errorf("error not in body: %+v", e)
				}
				got[e.Location] = true
			}
			for _, loc := range tc.locations {
				if !got[loc] {
					t.Errorf("missing error at %s, got %+v", loc, p.Errors)
				}
			}
			if len(p.Errors) != len(tc.locations) {
				t.Errorf("want %d errors, got %+v", len(tc.locations), p.Errors)
			}
		})
	}
}

func TestParams(t *testing.T) {
	for path, want := range map[string]int{
		"/v1/pets/7c9e6679-7425-40de-944b-e07fc1f90ae7?status=sold&limit=5": 200,
		"/v1/pets/nope": 400,
		"/v1/pets/7c9e6679-7425-40de-944b-e07fc1f90ae7?status=lost": 400,
		"/v1/pets/7c9e6679-7425-40de-944b-e07fc1f90ae7?limit=0":     400,
	} {
		if code, _, _ := do(t, httptest.NewRequest(http.MethodGet, path, nil)); code != want {
			t.Errorf("%s: got %d, want %d", path, code, want)
		}
	}
}

func multipartRequest(t *testing.T, fileSize int, description string) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if fileSize >= 0 {
		fw, _ := mw.CreateFormFile("file", "data.bin")
		_, _ = fw.Write(bytes.Repeat([]byte("x"), fileSize))
	}
	if description != "" {
		_ = mw.WriteField("description", description)
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/v1/uploads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestMultipart(t *testing.T) {
	rec := httptest.NewRecorder()
	router().ServeHTTP(rec, multipartRequest(t, 1024, "ok"))
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"size":1024`) {
		t.Fatalf("upload: got %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(uploadedPath); !os.IsNotExist(err) {
		t.Errorf("temporary upload file %s was not removed", uploadedPath)
	}

	code, ct, p := do(t, multipartRequest(t, -1, "ok"))
	if code != 400 || ct != "application/problem+json" || len(p.Errors) != 1 || p.Errors[0].Location != "file" {
		t.Errorf("missing file: got %d %q %+v", code, ct, p)
	}
	code, _, p = do(t, multipartRequest(t, 10, strings.Repeat("d", 21)))
	if code != 400 || len(p.Errors) != 1 || p.Errors[0].Location != "description" {
		t.Errorf("long description: got %d %+v", code, p)
	}
	code, ct, p = do(t, multipartRequest(t, maxFormBytes+1, ""))
	if code != 413 || ct != "application/problem+json" || p.Status != 413 {
		t.Errorf("oversized: got %d %q %+v", code, ct, p)
	}
	t.Logf("oversized problem: %+v", p)
}

func TestAssertConstraintsInCode(t *testing.T) {
	pet := Pet{Id: "7c9e6679-7425-40de-944b-e07fc1f90ae7", Name: "Rex", Status: "available", Address: Address{Street: "M", PostalCode: "1234 AB"}}
	if err := AssertPetConstraints(pet); err != nil {
		t.Fatalf("valid pet: %v", err)
	}
	pet.Status = "lost"
	pet.Name = "R"
	if err := AssertPetConstraints(pet); err == nil {
		t.Fatal("expected error")
	}
}

func TestOverHTTP(t *testing.T) {
	srv := httptest.NewServer(router())
	defer srv.Close()
	req := multipartRequest(t, maxFormBytes+1, "")
	out, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/uploads", req.Body)
	out.Header = req.Header
	res, err := http.DefaultClient.Do(out)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	t.Logf("%d %s %s", res.StatusCode, res.Header.Get("Content-Type"), body)
	if res.StatusCode != 413 {
		t.Fatal("want 413")
	}
	res, _ = http.Post(srv.URL+"/v1/pets", "application/json", strings.NewReader(`{"id":"x","name":"R","status":"lost","address":{"street":"","postalCode":"1"},"tags":["aa","aa"]}`))
	body, _ = io.ReadAll(res.Body)
	t.Logf("%d %s %s", res.StatusCode, res.Header.Get("Content-Type"), body)
}
