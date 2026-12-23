package blueprints

// = app/Modules/ContentBlock: daftar + form block (editor field sama dengan Fieldsets) + data dummy untuk preview.
// Satu block = satu baris content_blocks + satu komponen Astro site/src/components/blocks/{handle}.astro.
// Di konten, field "content_block" diperlakukan sebagai replicator ber-"blocks" (navigation/content.go).

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"draftcms-lite/internal/modules/activitylog"
	"draftcms-lite/internal/web"
)

// = ContentBlockForm::EXCLUDED_TYPES: block tidak boleh mengimpor fieldset / block lain (sekaligus mencegah siklus).
var blockExcluded = []string{"fieldset", "content_block"}

var blockHandleRe = regexp.MustCompile(`^[a-z][a-z0-9]*([-_][a-z0-9]+)*$`)

// Nama yang diketik user sengaja tidak ikut ditulis: isi file dieksekusi Astro.
const blockStub = `<section>

</section>
`

const sentence = "Lorem ipsum dolor sit amet, consectetur adipiscing elit. Sed do eiusmod tempor incididunt ut labore et dolore magna aliqua."

func siteSrc() string {
	dir := os.Getenv("SITE_VIEWS_DIR")
	if dir == "" {
		dir = "../site/src/views"
	}
	return filepath.Dir(filepath.Clean(dir))
}

func blockPath(handle string) string {
	return filepath.Join(siteSrc(), "components", "blocks", handle+".astro")
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// createBlockFile menulis komponen awal; file yang sudah ada tidak pernah ditimpa.
func createBlockFile(handle string) error {
	path := blockPath(handle)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	} else if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(blockStub)
	return err
}

// templatesReferencing = file di site/src yang meng-import komponen block ini secara langsung.
func templatesReferencing(handle string) (out []string) {
	re := regexp.MustCompile(`blocks/` + regexp.QuoteMeta(handle) + `([^\w-]|$)`)
	root := siteSrc()
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !slices.Contains([]string{".astro", ".ts", ".tsx", ".js", ".mjs"}, filepath.Ext(p)) {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil && re.Match(b) {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return
}

// retype mengganti "_type": old → new di semua kedalaman; true bila ada yang cocok.
func retype(v any, old, new string) bool {
	found := false
	switch t := v.(type) {
	case map[string]any:
		if t["_type"] == old {
			t["_type"], found = new, true
		}
		for _, x := range t {
			found = retype(x, old, new) || found
		}
	case []any:
		for _, x := range t {
			found = retype(x, old, new) || found
		}
	}
	return found
}

var contentColumns = [][2]string{{"entries", "data"}, {"taxonomy_terms", "data"}, {"global_set_variables", "data"}, {"trees", "tree"}}

type dbtx interface {
	Query(string, ...any) (*sql.Rows, error)
	Exec(string, ...any) (sql.Result, error)
}

// repoint memindahkan baris konten tersimpan dari block old ke new. new == "" hanya mengecek pemakaian, tanpa menulis.
func repoint(db dbtx, old, new string) (used bool, err error) {
	for _, c := range contentColumns {
		rows, err := db.Query("SELECT id," + c[1] + " FROM " + c[0] + " WHERE " + c[1] + " IS NOT NULL")
		if err != nil {
			return false, err
		}
		changed := map[string][]byte{}
		for rows.Next() {
			var id string
			var raw []byte
			if err := rows.Scan(&id, &raw); err != nil {
				rows.Close()
				return false, err
			}
			var v any
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber() // angka tidak boleh berubah saat ditulis ulang
			if dec.Decode(&v) != nil || !retype(v, old, new) {
				continue
			}
			used = true
			changed[id], _ = json.Marshal(v)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return false, err
		}
		if new == "" {
			continue
		}
		for id, b := range changed {
			if _, err := db.Exec("UPDATE "+c[0]+" SET "+c[1]+"=? WHERE id=?", string(b), id); err != nil {
				return false, err
			}
		}
	}
	return used, nil
}

/* ---------- preview ---------- */

func dummyFields(fields []any) map[string]any {
	out := map[string]any{}
	for _, raw := range fields {
		if f, ok := raw.(map[string]any); ok {
			out[anyToString(f["handle"])] = dummyValue(f)
		}
	}
	return out
}

// dummyValue: bentuknya sama dengan yang diterima komponen dari cms.ts.
func dummyValue(f map[string]any) any {
	label := anyToString(f["display"])
	if label == "" {
		label = Headline(anyToString(f["handle"]))
	}
	single := f["max_items"] == float64(1)
	options, _ := f["options"].([]any)
	image := map[string]any{"url": "/image-dummy/image-dummy.webp", "title": label, "alt": label}
	switch anyToString(f["type"]) {
	case "textarea", "markdown":
		return sentence
	case "bard":
		return "<p>" + sentence + "</p>"
	case "number":
		return 123
	case "toggle":
		return true
	case "date":
		return time.Now().Format("2006-01-02")
	case "select", "radio":
		if len(options) > 0 {
			return options[0]
		}
		return label
	case "checkbox":
		if options == nil {
			return []any{}
		}
		return options
	case "link":
		return "#"
	case "author":
		return map[string]any{"name": "Nama Penulis", "email": "penulis@example.com"}
	case "taxonomy":
		if single {
			return map[string]any{"title": label}
		}
		return []any{map[string]any{"title": label + " 1"}, map[string]any{"title": label + " 2"}}
	case "assets":
		if single {
			return image
		}
		return []any{image, image, image}
	case "replicator":
		sub, _ := f["replicator_fields"].([]any)
		return []any{dummyFields(sub), dummyFields(sub)}
	}
	return "Contoh " + label
}

/* ---------- route ---------- */

func RegisterContentBlocks(mux *http.ServeMux, a *web.App) {
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !web.CurrentUser(r).Can("configure fields") {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			h(w, r)
		}
	}
	// Turbo membuang respons POST berstatus 200, jadi render ulang karena gagal wajib 422.
	rejected := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
	}
	list := func(w http.ResponseWriter, r *http.Request, msg string) {
		rows, _ := web.Rows(a.DB, `SELECT id,name,handle FROM content_blocks ORDER BY name`)
		if msg != "" {
			rejected(w)
		}
		a.Render(w, r, "contentblocks/index.html", map[string]any{"Rows": rows, "Error": msg})
	}
	form := func(w http.ResponseWriter, r *http.Request, st State, name string) {
		types := []Option{}
		for _, o := range Fieldtypes {
			if !slices.Contains(blockExcluded, o.Value) {
				types = append(types, o)
			}
		}
		ed := editorData()
		ed["fieldtypes"] = types
		if r.Method == http.MethodPost {
			rejected(w)
		}
		a.Render(w, r, "contentblocks/form.html", map[string]any{"State": st, "Extra": map[string]any{"name": name}, "Lookups": lookups(a), "Editor": ed})
	}

	a.Admin(mux, "GET /content-block", guard(func(w http.ResponseWriter, r *http.Request) { list(w, r, "") }))
	a.Admin(mux, "GET /content-block/create", guard(func(w http.ResponseWriter, r *http.Request) {
		form(w, r, State{Tabs: fieldsetTabs, Fields: []Field{}, Errors: map[string]string{}}, "")
	}))
	a.Admin(mux, "GET /content-block/{id}/edit", guard(func(w http.ResponseWriter, r *http.Request) {
		var id int64
		var name, handle string
		var raw []byte
		var collapsed bool
		if a.DB.QueryRow(`SELECT id,name,handle,fields,fields_collapsed_by_default FROM content_blocks WHERE id=?`, r.PathValue("id")).Scan(&id, &name, &handle, &raw, &collapsed) != nil {
			http.NotFound(w, r)
			return
		}
		var fields []any
		json.Unmarshal(raw, &fields)
		form(w, r, State{ID: id, Handle: handle, FieldsCollapsedByDefault: collapsed, Tabs: fieldsetTabs, Fields: FromStorage(fields), Errors: map[string]string{}}, name)
	}))

	a.Admin(mux, "POST /content-block/save", guard(func(w http.ResponseWriter, r *http.Request) {
		var st State
		if err := json.Unmarshal([]byte(r.FormValue("state")), &st); err != nil {
			http.Error(w, "Bad state: "+err.Error(), 400)
			return
		}
		name := strings.TrimSpace(r.FormValue("name"))
		st.Tabs, st.Fields, st.Errors = fieldsetTabs, NormalizeTree(st.Fields), map[string]string{}
		old := ""
		if st.ID != 0 && a.DB.QueryRow(`SELECT handle FROM content_blocks WHERE id=?`, st.ID).Scan(&old) != nil {
			http.NotFound(w, r)
			return
		}
		if name == "" || len([]rune(name)) > 255 {
			st.Errors["name"] = "The name field is required and must not be greater than 255 characters."
		}
		var n int
		a.DB.QueryRow(`SELECT COUNT(*) FROM content_blocks WHERE handle=? AND id<>?`, st.Handle, st.ID).Scan(&n)
		renaming := old != "" && old != st.Handle
		switch {
		case len(st.Handle) > 100 || !blockHandleRe.MatchString(st.Handle):
			st.Errors["handle"] = "Use lowercase letters and numbers, separated by - or _, starting with a letter."
		case n > 0:
			st.Errors["handle"] = "The handle has already been taken."
		case old != st.Handle && exists(blockPath(st.Handle)): // komponen tulisan tangan tidak pernah diambil alih
			st.Errors["handle"] = "An Astro file with this handle already exists."
		case renaming:
			if files := templatesReferencing(old); len(files) > 0 {
				st.Errors["handle"] = "Update these templates first, they use the old handle: " + strings.Join(files, ", ")
			}
		}
		for k, v := range ValidateTree(st.Fields, "fields", nil, nil, lookupsFor(lookups(a)), st.Fields) {
			st.Errors[k] = v
		}
		for i, f := range st.Fields {
			if slices.Contains(blockExcluded, f.Type) {
				st.Errors["fields."+web.Itoa(int64(i))+".type"] = "This field type is not available in a Content Block."
			} else if f.Handle == "component" {
				st.Errors["fields."+web.Itoa(int64(i))+".handle"] = `"component" is a reserved handle.`
			}
		}
		if len(st.Errors) > 0 {
			form(w, r, st, name)
			return
		}
		fields := make([]map[string]any, len(st.Fields))
		for i, f := range st.Fields {
			fields[i] = ToStorage(f, false)
		}
		data, _ := json.Marshal(fields)

		id := st.ID
		err := func() error {
			tx, err := a.DB.Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback()
			if id == 0 {
				res, err := tx.Exec(`INSERT INTO content_blocks(name,handle,fields,fields_collapsed_by_default,created_at,updated_at) VALUES(?,?,?,?,?,?)`, name, st.Handle, string(data), st.FieldsCollapsedByDefault, web.Now(), web.Now())
				if err != nil {
					return err
				}
				id, _ = res.LastInsertId()
			} else if _, err := tx.Exec(`UPDATE content_blocks SET name=?,handle=?,fields=?,fields_collapsed_by_default=?,updated_at=? WHERE id=?`, name, st.Handle, string(data), st.FieldsCollapsedByDefault, web.Now(), id); err != nil {
				return err
			}
			// File disentuh paling akhir, jadi gagal di situ membatalkan database.
			if renaming {
				if _, err := repoint(tx, old, st.Handle); err != nil {
					return err
				}
				if exists(blockPath(old)) {
					if err := os.Rename(blockPath(old), blockPath(st.Handle)); err != nil {
						return err
					}
				}
			}
			if err := createBlockFile(st.Handle); err != nil {
				return err
			}
			return tx.Commit()
		}()
		if err != nil {
			st.Errors["save"] = "Could not save: " + err.Error()
			form(w, r, st, name)
			return
		}
		activitylog.Record(a, web.CurrentUser(r).ID, map[bool]string{true: "created", false: "updated"}[st.ID == 0], "content_block", web.Itoa(id), "content block '"+st.Handle+"'", nil)
		web.Flash(w, "Content Block saved.")
		http.Redirect(w, r, a.CP("/content-block/"+web.Itoa(id)+"/edit"), http.StatusFound)
	}))

	// Ditolak selama masih dipakai. File-nya bisa berisi markup tulisan tangan, jadi dipindah ke storage, bukan dihapus.
	a.Admin(mux, "POST /content-block/{id}/delete", guard(func(w http.ResponseWriter, r *http.Request) {
		var handle string
		if a.DB.QueryRow(`SELECT handle FROM content_blocks WHERE id=?`, r.PathValue("id")).Scan(&handle) != nil {
			http.NotFound(w, r)
			return
		}
		used, err := repoint(a.DB, handle, "")
		if err != nil {
			list(w, r, "Could not check where this Content Block is used: "+err.Error())
			return
		}
		if used || len(templatesReferencing(handle)) > 0 {
			list(w, r, "This Content Block is still used by saved content or a template. Remove it there first.")
			return
		}
		if exists(blockPath(handle)) {
			backup := filepath.Join("storage", "content-block-trash", handle+"-"+time.Now().Format("20060102-150405")+".astro")
			if err = os.MkdirAll(filepath.Dir(backup), 0o755); err == nil {
				err = os.Rename(blockPath(handle), backup)
			}
			if err != nil {
				list(w, r, "Could not move the Astro file: "+err.Error())
				return
			}
		}
		if _, err := a.DB.Exec(`DELETE FROM content_blocks WHERE id=?`, r.PathValue("id")); err != nil {
			list(w, r, "Could not delete: "+err.Error())
			return
		}
		activitylog.Record(a, web.CurrentUser(r).ID, "deleted", "content_block", r.PathValue("id"), "content block '"+handle+"'", nil)
		web.Flash(w, "Content Block deleted.")
		http.Redirect(w, r, a.CP("/content-block"), http.StatusFound)
	}))

	// Dibaca Astro (/preview/block/{id}, cookie sesi diteruskan). Editor juga memakai preview, jadi cukup "access cp".
	a.Admin(mux, "GET /content-block/api/preview/{id}", func(w http.ResponseWriter, r *http.Request) {
		var handle string
		var raw []byte
		if a.DB.QueryRow(`SELECT handle,fields FROM content_blocks WHERE id=?`, r.PathValue("id")).Scan(&handle, &raw) != nil {
			http.NotFound(w, r)
			return
		}
		var fields []any
		json.Unmarshal(raw, &fields)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"handle": handle, "content": dummyFields(fields)})
	})
}
