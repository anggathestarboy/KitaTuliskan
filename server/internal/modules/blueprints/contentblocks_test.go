package blueprints

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"draftcms-lite/internal/db"
	"draftcms-lite/internal/modules/navigation"
	"draftcms-lite/internal/web"
)

// Alur penuh ContentBlockTest.php. Butuh MySQL lokal; dilewati kalau tidak ada.
func TestContentBlockFlow(t *testing.T) {
	d, err := db.Open("127.0.0.1", "3306", "root", "", "draftcms_lite_test_blocks", true)
	if err != nil {
		t.Skip("MySQL tidak tersedia:", err)
	}
	t.Cleanup(func() { d.Exec("DROP DATABASE draftcms_lite_test_blocks") })
	a := web.New(d, "admin-panel", "../../../templates")
	root := t.TempDir()
	t.Setenv("SITE_VIEWS_DIR", filepath.Join(root, "views"))
	t.Cleanup(func() { os.RemoveAll("storage") })
	mux := http.NewServeMux()
	Register(mux, a)
	RegisterContentBlocks(mux, a)
	d.Exec(`INSERT INTO users(id,name,email,email_verified_at,password) VALUES('u1','Root','r@x.test',NOW(),'x')`)
	d.Exec(`INSERT INTO roles(id,handle,title,permissions) VALUES(1,'super','Super','["super"]')`)
	d.Exec(`INSERT INTO role_user VALUES(1,'u1')`)
	rec := httptest.NewRecorder()
	a.Login(rec, httptest.NewRequest("GET", "/", nil), "u1")
	cookie := rec.Result().Cookies()[0]

	call := func(method, path string, form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/admin-panel"+path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		a.LoadUser(mux).ServeHTTP(w, r)
		return w
	}
	save := func(id int, handle, fields string) *httptest.ResponseRecorder {
		return call("POST", "/content-block/save", url.Values{"name": {"Card"}, "state": {`{"id":` + strconv.Itoa(id) + `,"handle":"` + handle + `","fields":` + fields + `}`}})
	}
	heading := `[{"handle":"heading","display":"Block heading","type":"text","required":true}]`
	file := func(h string) string { b, _ := os.ReadFile(blockPath(h)); return string(b) }
	must := func(w *httptest.ResponseRecorder, code int, contains string) {
		t.Helper()
		if w.Code != code || !strings.Contains(w.Body.String(), contains) {
			t.Fatalf("status %d (mau %d), tanpa %q:\n%s", w.Code, code, contains, w.Body.String())
		}
	}

	must(save(0, "card", heading), 302, "")
	if file("card") != blockStub {
		t.Fatalf("stub: %q", file("card"))
	}
	os.WriteFile(blockPath("card"), []byte("edited"), 0o644)
	must(save(1, "card", heading), 302, "")
	if file("card") != "edited" {
		t.Fatal("hand edit hilang")
	}
	os.WriteFile(blockPath("manual"), []byte("manual"), 0o644)
	for _, h := range []string{"../x", "Zz Test", "card", "manual"} {
		must(save(0, h, "[]"), 422, "")
	}
	must(save(0, "bad", `[{"handle":"component","display":"C","type":"text"}]`), 422, "reserved handle")
	must(save(0, "bad", `[{"type":"content_block"}]`), 422, "not available in a Content Block")
	must(call("GET", "/content-block", nil), 200, "Card")
	must(call("GET", "/content-block/create", nil), 200, "New Content Block")
	must(call("GET", "/content-block/1/edit", nil), 200, "Block heading")
	must(call("GET", "/content-block/api/preview/1", nil), 200, "Contoh Block heading")

	// Field content_block di konten: diperluas, divalidasi, baris tak dikenal dibuang.
	d.Exec(`INSERT INTO blueprints(namespace,handle,data) VALUES('globals.site','site','{"fields":[{"handle":"content_blocks","display":"Content Blocks","type":"content_block","localizable":true}]}')`)
	bp := navigation.BlueprintFor(a, "globals", "site", "")
	_, err = navigation.Validate(a, "", bp.Fields, map[string]any{"content_blocks": []any{map[string]any{"_type": "card"}}})
	if _, all, _ := navigation.FieldErrsOf(err); all["content_blocks.0.heading"] == "" {
		t.Fatal("field wajib block tidak divalidasi:", err)
	}
	if _, err = navigation.Validate(a, "", bp.Fields, map[string]any{"content_blocks": []any{map[string]any{"_type": "nope"}}}); err == nil {
		t.Fatal("block tak dikenal lolos")
	}
	clean, err := navigation.Validate(a, "", bp.Fields, map[string]any{"content_blocks": []any{map[string]any{"_type": "card", "_enabled": false, "heading": "Hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	row := clean["content_blocks"].([]any)[0].(map[string]any)
	if row["_type"] != "card" || row["_enabled"] != false || row["heading"] != "Hi" {
		t.Fatal("baris:", row)
	}
	filled := navigation.Fill(bp.Fields, map[string]any{"content_blocks": []any{map[string]any{"_type": "gone"}, map[string]any{"_type": "card", "heading": "Hi"}}})
	if rows := filled["content_blocks"].([]any); len(rows) != 1 {
		t.Fatal("fill:", rows)
	}

	// Dipakai konten: hapus ditolak, ganti handle ikut mengubah baris tersimpan dan nama file.
	raw, _ := json.Marshal(clean)
	d.Exec(`INSERT INTO global_sets(handle,title,settings) VALUES('site','Site','{}')`)
	d.Exec(`INSERT INTO global_set_variables(handle,data) VALUES('site',?)`, string(raw))
	must(call("POST", "/content-block/1/delete", nil), 422, "still used")

	os.MkdirAll(filepath.Join(root, "views"), 0o755)
	tpl := filepath.Join(root, "views", "x.astro")
	os.WriteFile(tpl, []byte("import C from '../components/blocks/card.astro';"), 0o644)
	must(save(1, "teaser", heading), 422, "views/x.astro")
	os.Remove(tpl)
	must(save(1, "teaser", heading), 302, "")
	var got string
	d.QueryRow(`SELECT JSON_UNQUOTE(JSON_EXTRACT(data,'$.content_blocks[0]._type')) FROM global_set_variables`).Scan(&got)
	if got != "teaser" || file("teaser") != "edited" || file("card") != "" {
		t.Fatal("rename:", got, file("teaser"), file("card"))
	}

	// Tidak dipakai: baris database hilang, file pindah ke trash.
	d.Exec(`DELETE FROM global_set_variables`)
	must(call("POST", "/content-block/1/delete", nil), 302, "")
	trash, _ := filepath.Glob("storage/content-block-trash/teaser-*.astro")
	if exists(blockPath("teaser")) || len(trash) != 1 {
		t.Fatal("trash:", trash)
	}
}

func TestContentBlockBlueprintField(t *testing.T) {
	f := NormalizeTree([]Field{{Type: "content_block"}})[0]
	if f.Handle != "content_blocks" || ToStorage(f, true)["localizable"] != true {
		t.Fatal(f)
	}
	if errs := ValidateTree([]Field{f}, "fields", []string{"main"}, nil, Lookups{}, nil); len(errs) != 0 {
		t.Fatal(errs)
	}
	if errs := ValidateTree([]Field{f}, "fields", nil, nil, Lookups{}, nil); errs["fields.0.options"] == "" {
		t.Fatal("harus ditolak di luar level teratas:", errs)
	}
}
