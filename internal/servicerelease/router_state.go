package servicerelease

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

var errRouteClosed = errors.New("private router is closed")

type Registration struct {
	Digest, Attempt string
	Handler         http.Handler
}
type routeStore struct {
	path     string
	lockFile *os.File
}

// OpenDurableRouter owns one writer lock for the lifetime of the router. Its
// directory must be private and managed by the service operator. The saved
// identity never supplies or modifies handlers or their destinations.
func OpenDurableRouter(path, initial string, registrations []Registration) (*Router, error) {
	if !filepath.IsAbs(path) || len(registrations) == 0 || len(registrations) > 4 {
		return nil, ErrInvalid
	}
	dirInfo, err := os.Lstat(filepath.Dir(path))
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode().Perm()&0077 != 0 {
		return nil, errors.New("route state needs a private directory")
	}
	slots := make(map[string]routeSlot, len(registrations))
	for _, entry := range registrations {
		if _, dupe := slots[entry.Digest]; dupe || !digest.MatchString(entry.Digest) || !attemptID.MatchString(entry.Attempt) || entry.Handler == nil {
			return nil, ErrInvalid
		}
		slots[entry.Digest] = routeSlot{entry.Attempt, entry.Handler}
	}
	if _, ok := slots[initial]; !ok {
		return nil, ErrInvalid
	}
	lock, err := lockRoute(path + ".lock")
	if err != nil {
		return nil, err
	}
	store := &routeStore{path, lock}
	current, err := store.load()
	if errors.Is(err, os.ErrNotExist) {
		current = Snapshot{initial, 1}
		_, err = store.write(current)
	}
	if err != nil {
		_ = store.close()
		return nil, err
	}
	if _, ok := slots[current.Digest]; !ok {
		_ = store.close()
		return nil, errors.New("saved active release has not been registered")
	}
	return &Router{slots: slots, current: current, store: store}, nil
}
func (s *routeStore) load() (Snapshot, error) {
	var snapshot Snapshot
	info, err := os.Lstat(s.path)
	if err != nil {
		return snapshot, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1024 {
		return snapshot, errors.New("unsafe route state file")
	}
	f, err := os.Open(s.path)
	if err != nil {
		return snapshot, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 1025))
	d.DisallowUnknownFields()
	if d.Decode(&snapshot) != nil || d.Decode(new(any)) != io.EOF || !digest.MatchString(snapshot.Digest) || snapshot.Generation == 0 {
		return Snapshot{}, errors.New("invalid private route state")
	}
	return snapshot, nil
}

// write returns committed=true when rename succeeded, even if the directory
// sync errors. The caller must reconcile or roll back an uncertain response.
func (s *routeStore) write(snapshot Snapshot) (committed bool, err error) {
	dir := filepath.Dir(s.path)
	parent, err := os.Open(dir)
	if err != nil {
		return false, err
	}
	defer parent.Close()
	f, err := os.CreateTemp(dir, ".route-state-")
	if err != nil {
		return false, err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(snapshot); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return false, err
	}
	if err = os.Rename(f.Name(), s.path); err != nil {
		return false, err
	}
	return true, parent.Sync()
}
func (s *routeStore) close() error { return s.lockFile.Close() }
