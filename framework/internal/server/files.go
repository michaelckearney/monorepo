package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// File is a file the shell uploaded for a page, or one the app offers for
// the shell to save.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	// Path is where it is on the server.
	Path string `json:"-"`
}

var (
	filesMu sync.Mutex
	files   = map[string]File{}
)

// Lookup is a file by its ID.
func Lookup(id string) (File, error) {
	filesMu.Lock()
	defer filesMu.Unlock()
	f, ok := files[id]
	if !ok {
		return File{}, errors.New("there is no file " + id)
	}
	return f, nil
}

// Offer makes the file at path, called name, one the shell can save, and
// returns its ID.
func Offer(path, name string) (File, error) {
	st, err := os.Stat(path)
	if err != nil {
		return File{}, err
	}
	f := File{ID: NewToken()[:16], Name: name, Size: st.Size(), Path: path}
	filesMu.Lock()
	files[f.ID] = f
	filesMu.Unlock()
	return f, nil
}

// upload is POST /desktop/files?name=<name>: the body is the file. It is
// kept in the app's files folder, and its ID returned.
func (s *Server) upload(dir func() string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Query().Get("name"))
		if name == "." || name == "/" || name == "" {
			http.Error(w, "the file needs a name", http.StatusBadRequest)
			return
		}
		if dir == nil {
			http.Error(w, "this server keeps no files", http.StatusNotFound)
			return
		}
		folder := filepath.Join(dir(), "uploads")
		if err := os.MkdirAll(folder, 0o700); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		id := NewToken()[:16]
		path := filepath.Join(folder, id+"-"+strings.ReplaceAll(name, string(filepath.Separator), "_"))
		out, err := os.Create(path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		n, err := io.Copy(out, r.Body)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(path)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		f := File{ID: id, Name: name, Size: n, Path: path}
		filesMu.Lock()
		files[id] = f
		filesMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(f)
	}
}

// download is GET /desktop/files/{id}.
func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	f, err := Lookup(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(f.Name, `"`, "")+`"`)
	http.ServeFile(w, r, f.Path)
}
