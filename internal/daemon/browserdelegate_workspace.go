//go:build !windows

package daemon

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
	"golang.org/x/sys/unix"
)

const browserDelegateWorkspaceEvent = "browser_delegate.workspace_cleanup"

// Directory flocks serialize cooperating daemons without a replaceable lock
// file. A workspace descriptor stays locked for the callback's entire lifetime;
// CLOEXEC prevents a provider from keeping it alive after daemon death.
// No unowned legacy cbd-* directory is discovered or adopted here.
type browserDelegateNamespace struct {
	dir   *os.File
	path  string
	owner browserDelegateNamespaceOwner
}

type browserDelegateNamespaceOwner struct {
	Version   int    `json:"version"`
	Binding   string `json:"binding"`
	RunDevice uint64 `json:"run_device"`
	RunInode  uint64 `json:"run_inode"`
	Device    uint64 `json:"device"`
	Inode     uint64 `json:"inode"`
}

type browserDelegateWorkspaceOwner struct {
	Version    int    `json:"version"`
	Role       string `json:"role"`
	RunID      string `json:"run_id"`
	Device     uint64 `json:"device"`
	Inode      uint64 `json:"inode"`
	RootDevice uint64 `json:"root_device"`
	RootInode  uint64 `json:"root_inode"`
	AuditAfter int64  `json:"audit_after"`
}

type browserDelegateWorkspaceAudit struct {
	Version       int    `json:"version"`
	RunID         string `json:"run_id"`
	Role          string `json:"role"`
	Reason        string `json:"reason"`
	Phase         string `json:"phase"`
	CorrelationID string `json:"-"`
	After         int64  `json:"-"`
}

type browserDelegateWorkspaceStore interface {
	browserDelegateWorkspaceRun(string) (*runtime.Run, error)
	browserDelegateWorkspaceHead() (int64, error)
	auditBrowserDelegateWorkspace(browserDelegateWorkspaceAudit) error
}

func (a *runtimeStoreAdapter) browserDelegateWorkspaceRun(id string) (*runtime.Run, error) {
	return a.store.GetRun(id)
}

func (a *runtimeStoreAdapter) browserDelegateWorkspaceHead() (int64, error) {
	return a.store.StreamHead(runtime.StreamSystem)
}

func browserDelegateWorkspaceAuditFor(owner browserDelegateWorkspaceOwner, reason, phase string) browserDelegateWorkspaceAudit {
	identity, _ := json.Marshal(owner)
	digest := sha256.Sum256(identity)
	return browserDelegateWorkspaceAudit{Version: 1, RunID: owner.RunID, Role: owner.Role, Reason: reason, Phase: phase, CorrelationID: hex.EncodeToString(digest[:16]), After: owner.AuditAfter}
}

func (a *runtimeStoreAdapter) auditBrowserDelegateWorkspace(ev browserDelegateWorkspaceAudit) error {
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	// The namespace lock serializes this exact cleanup identity across daemons.
	// Bound replay from creation's durable baseline, rather than silently
	// treating a truncated history as proof that no outcome was committed.
	head, err := a.store.StreamHead(runtime.StreamSystem)
	if err != nil {
		return err
	}
	if ev.After < 0 || ev.After > head || head-ev.After > 4096 {
		return errors.New("browser callback: audit history uncertain")
	}
	after := ev.After
	for after < head {
		events, err := a.store.EventsForStream(runtime.StreamSystem, after, 500)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			return errors.New("browser callback: audit history incomplete")
		}
		for _, event := range events {
			after = event.Seq
			if event.Kind != browserDelegateWorkspaceEvent || event.CorrelationID != ev.CorrelationID {
				continue
			}
			var previous browserDelegateWorkspaceAudit
			if err := json.Unmarshal([]byte(event.Payload), &previous); err != nil {
				return err
			}
			if previous.Phase == ev.Phase {
				return nil
			}
		}
	}
	return a.store.Update(func(tx *runtime.Tx) error {
		_, err := tx.AppendEvent(runtime.Event{Stream: runtime.StreamSystem, Source: runtime.SourceSystem, Kind: browserDelegateWorkspaceEvent, CorrelationID: ev.CorrelationID, At: time.Now(), Payload: string(payload)})
		return err
	})
}

func browserDelegateNamespacePath(runDir string) (string, error) {
	canonical, err := filepath.EvalSymlinks(runDir)
	if err != nil {
		return "", errors.New("browser callback: run directory unavailable")
	}
	canonical, err = filepath.Abs(canonical)
	if err != nil {
		return "", errors.New("browser callback: run directory unavailable")
	}
	tmp, err := filepath.EvalSymlinks("/tmp")
	if err != nil {
		return "", errors.New("browser callback: temporary directory unavailable")
	}
	digest := sha256.Sum256([]byte(canonical))
	return filepath.Join(tmp, fmt.Sprintf("cbw-%d-%x", os.Getuid(), digest[:12])), nil
}

// Open every canonical component without following symlinks. In particular,
// macOS's /tmp alias is resolved once, never used as a mutable cleanup root.
func openBrowserDelegateDirectory(path string) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("browser callback: noncanonical directory")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("browser callback: directory unavailable")
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		unix.Close(fd)
		if openErr != nil {
			return nil, errors.New("browser callback: directory unavailable or substituted")
		}
		fd = next
	}
	return os.NewFile(uintptr(fd), "browser callback directory"), nil
}

func browserDelegatePrivateStat(fd int, kind uint32, mode uint32) (unix.Stat_t, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return st, errors.New("browser callback: metadata unavailable")
	}
	if st.Uid != uint32(os.Getuid()) || uint32(st.Mode)&unix.S_IFMT != kind || uint32(st.Mode)&07777 != mode || (kind == unix.S_IFREG && st.Nlink != 1) {
		return st, errors.New("browser callback: unsafe ownership or permissions")
	}
	return st, nil
}

func browserDelegateSameEntry(parent *os.File, name string, expected unix.Stat_t) error {
	var st unix.Stat_t
	if err := unix.Fstatat(int(parent.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil || st.Dev != expected.Dev || st.Ino != expected.Ino || st.Mode != expected.Mode || st.Uid != expected.Uid {
		return errors.New("browser callback: directory entry substituted")
	}
	return nil
}

func openBrowserDelegateChild(parent *os.File, name string) (*os.File, error) {
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("browser callback: owned directory unavailable")
	}
	return os.NewFile(uintptr(fd), "browser callback directory"), nil
}

func readBrowserDelegateOwner(parent *os.File, target any) error {
	return readBrowserDelegateMetadata(parent, ".owner", target)
}

func readBrowserDelegateMetadata(parent *os.File, name string, target any) error {
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return errors.New("browser callback: ownership metadata missing or unsafe")
	}
	f := os.NewFile(uintptr(fd), "browser callback ownership")
	defer f.Close()
	st, err := browserDelegatePrivateStat(fd, unix.S_IFREG, 0600)
	if err != nil || st.Size > 1024 {
		return errors.New("browser callback: ownership metadata unsafe")
	}
	data, err := io.ReadAll(io.LimitReader(f, 1025))
	if err != nil || len(data) > 1024 {
		return errors.New("browser callback: ownership metadata unavailable")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return errors.New("browser callback: unknown ownership metadata")
	}
	canonical, err := json.Marshal(target)
	if err != nil || !bytes.Equal(data, canonical) {
		return errors.New("browser callback: noncanonical ownership metadata")
	}
	return browserDelegateSameEntry(parent, name, st)
}

func writeBrowserDelegateOwner(parent *os.File, owner any) error {
	return writeBrowserDelegateMetadata(parent, ".owner", owner)
}

func writeBrowserDelegateMetadata(parent *os.File, name string, owner any) error {
	data, err := json.Marshal(owner)
	if err != nil || len(data) > 1024 {
		return errors.New("browser callback: invalid ownership metadata")
	}
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return errors.New("browser callback: ownership publication failed")
	}
	f := os.NewFile(uintptr(fd), "browser callback ownership")
	_, writeErr := f.Write(data)
	syncErr := f.Sync()
	closeErr := f.Close()
	if errors.Join(writeErr, syncErr, closeErr) != nil {
		return errors.New("browser callback: ownership publication failed")
	}
	return nil
}

func (d *Daemon) openBrowserDelegateNamespace(create bool) (*browserDelegateNamespace, error) {
	if create {
		if err := os.MkdirAll(d.cfg.RunDir, 0700); err != nil {
			return nil, errors.New("browser callback: run directory creation failed")
		}
	}
	path, err := browserDelegateNamespacePath(d.cfg.RunDir)
	if err != nil {
		return nil, err
	}
	canonicalRun, err := filepath.EvalSymlinks(d.cfg.RunDir)
	if err != nil {
		return nil, err
	}
	canonicalRun, err = filepath.Abs(canonicalRun)
	if err != nil {
		return nil, err
	}
	run, err := openBrowserDelegateDirectory(canonicalRun)
	if err != nil {
		return nil, err
	}
	defer run.Close()
	runStat, err := browserDelegatePrivateStat(int(run.Fd()), unix.S_IFDIR, 0700)
	if err != nil {
		return nil, err
	}
	// Serialize namespace initialization too: a cooperating opener must not
	// mistake the creator's not-yet-published manifest for an abandoned root.
	if err := lockBrowserDelegateNamespace(run); err != nil {
		return nil, errors.New("browser callback: run directory lock failed")
	}
	tmp, err := openBrowserDelegateDirectory(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer tmp.Close()
	name := filepath.Base(path)
	created := false
	if create {
		err = unix.Mkdirat(int(tmp.Fd()), name, 0700)
		created = err == nil
		if err != nil && !errors.Is(err, unix.EEXIST) {
			return nil, errors.New("browser callback: namespace creation failed")
		}
	} else {
		var st unix.Stat_t
		if err := unix.Fstatat(int(tmp.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); errors.Is(err, unix.ENOENT) {
			return nil, nil
		} else if err != nil {
			return nil, errors.New("browser callback: namespace unavailable")
		}
	}
	dir, err := openBrowserDelegateChild(tmp, name)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			dir.Close()
		}
	}()
	if err := lockBrowserDelegateNamespace(dir); err != nil {
		return nil, errors.New("browser callback: namespace lock failed")
	}
	st, err := browserDelegatePrivateStat(int(dir.Fd()), unix.S_IFDIR, 0700)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(canonicalRun))
	owner := browserDelegateNamespaceOwner{Version: 1, Binding: hex.EncodeToString(digest[:]), RunDevice: uint64(runStat.Dev), RunInode: uint64(runStat.Ino), Device: uint64(st.Dev), Inode: uint64(st.Ino)}
	if created {
		if err := writeBrowserDelegateOwner(dir, owner); err != nil {
			return nil, err
		}
	} else {
		var recorded browserDelegateNamespaceOwner
		if err := readBrowserDelegateOwner(dir, &recorded); err != nil {
			return nil, err
		}
		if recorded != owner {
			return nil, errors.New("browser callback: namespace binding substituted")
		}
	}
	if err := browserDelegateSameEntry(tmp, name, st); err != nil {
		return nil, err
	}
	ok = true
	return &browserDelegateNamespace{dir: dir, path: path, owner: owner}, nil
}

func lockBrowserDelegateNamespace(dir *os.File) error {
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return nil
		}
		if (!errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN)) || !time.Now().Before(deadline) {
			return errors.New("browser callback: namespace busy or lock unavailable")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func browserDelegateNames(dir *os.File, limit int) ([]string, error) {
	if _, err := dir.Seek(0, 0); err != nil {
		return nil, errors.New("browser callback: directory enumeration failed")
	}
	names, err := dir.Readdirnames(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, errors.New("browser callback: directory enumeration failed")
	}
	if len(names) > limit {
		return nil, errors.New("browser callback: directory entry bound exceeded")
	}
	return names, nil
}

func validBrowserDelegateRunID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func validBrowserDelegateWorkspaceName(name string) bool {
	if len(name) != 18 || !strings.HasPrefix(name, "w-") {
		return false
	}
	_, err := hex.DecodeString(name[2:])
	return err == nil && name == strings.ToLower(name)
}

func (d *Daemon) createBrowserDelegateWorkspace(runID string) (string, func() error, error) {
	store, ok := d.cfg.Store.(browserDelegateWorkspaceStore)
	if !ok || !validBrowserDelegateRunID(runID) {
		return "", nil, errors.New("browser callback: durable ownership unavailable")
	}
	run, err := store.browserDelegateWorkspaceRun(runID)
	if err != nil || run == nil || run.ID != runID || run.Role != "browser_executor" || run.Kind != runtime.RunAgent || run.Status.Terminal() {
		return "", nil, errors.New("browser callback: invalid browser Run ownership")
	}
	auditAfter, err := store.browserDelegateWorkspaceHead()
	if err != nil {
		return "", nil, errors.New("browser callback: durable audit unavailable")
	}
	ns, err := d.openBrowserDelegateNamespace(true)
	if err != nil {
		return "", nil, err
	}
	defer ns.dir.Close()
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", nil, errors.New("browser callback: workspace identity unavailable")
	}
	name := "w-" + hex.EncodeToString(random[:])
	if len(filepath.Join(ns.path, name, "mcp.sock")) > 100 {
		return "", nil, errors.New("browser callback: socket path exceeds platform bound")
	}
	if err := unix.Mkdirat(int(ns.dir.Fd()), name, 0700); err != nil {
		return "", nil, errors.New("browser callback: workspace creation failed")
	}
	workspace, err := openBrowserDelegateChild(ns.dir, name)
	if err != nil {
		return "", nil, err
	}
	// Initialization failures preserve the exact partial directory. Missing or
	// truncated ownership metadata is never sufficient authority for recovery.
	initialized := false
	defer func() {
		if !initialized {
			workspace.Close()
		}
	}()
	if err := unix.Flock(int(workspace.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return "", nil, errors.New("browser callback: lifetime lock failed")
	}
	st, err := browserDelegatePrivateStat(int(workspace.Fd()), unix.S_IFDIR, 0700)
	if err != nil {
		return "", nil, err
	}
	if err := unix.Mkdirat(int(workspace.Fd()), "root", 0700); err != nil {
		return "", nil, errors.New("browser callback: root creation failed")
	}
	root, err := openBrowserDelegateChild(workspace, "root")
	if err != nil {
		return "", nil, err
	}
	rootStat, statErr := browserDelegatePrivateStat(int(root.Fd()), unix.S_IFDIR, 0700)
	root.Close()
	if statErr != nil {
		return "", nil, statErr
	}
	owner := browserDelegateWorkspaceOwner{Version: 1, Role: "browser_executor", RunID: runID, Device: uint64(st.Dev), Inode: uint64(st.Ino), RootDevice: uint64(rootStat.Dev), RootInode: uint64(rootStat.Ino), AuditAfter: auditAfter}
	if err := writeBrowserDelegateOwner(workspace, owner); err != nil {
		return "", nil, err
	}
	if err := browserDelegateSameEntry(ns.dir, name, st); err != nil {
		return "", nil, err
	}
	initialized = true
	var once sync.Once
	var cleanupErr error
	cleanup := func() error {
		once.Do(func() {
			defer func() { cleanupErr = errors.Join(cleanupErr, workspace.Close()) }()
			current, err := d.openBrowserDelegateNamespace(false)
			if err != nil {
				cleanupErr = err
				return
			}
			if current == nil || current.owner != ns.owner {
				cleanupErr = errors.New("browser callback: namespace disappeared or substituted")
				if current != nil {
					current.dir.Close()
				}
				return
			}
			defer current.dir.Close()
			cleanupErr = d.removeBrowserDelegateWorkspace(current, name, workspace, owner, "normal")
		})
		return cleanupErr
	}
	return filepath.Join(ns.path, name), cleanup, nil
}

func (d *Daemon) recoverBrowserDelegateWorkspaces() error {
	ns, err := d.openBrowserDelegateNamespace(false)
	if err != nil || ns == nil {
		return err
	}
	defer ns.dir.Close()
	names, err := browserDelegateNames(ns.dir, 1024)
	if err != nil {
		return err
	}
	var result error
	intents := make(map[string]bool)
	for _, name := range names {
		if strings.HasPrefix(name, "d-") && validBrowserDelegateWorkspaceName("w-"+name[2:]) {
			intents["w-"+name[2:]] = true
		}
	}
	for _, name := range names {
		if name == ".owner" {
			continue
		}
		if strings.HasPrefix(name, "d-") && validBrowserDelegateWorkspaceName("w-"+name[2:]) {
			continue
		}
		if !validBrowserDelegateWorkspaceName(name) {
			result = errors.Join(result, errors.New("browser callback: unknown namespace entry preserved"))
			continue
		}
		delete(intents, name)
		result = errors.Join(result, d.recoverBrowserDelegateWorkspace(ns, name))
	}
	for name := range intents {
		result = errors.Join(result, d.recoverBrowserDelegateWorkspace(ns, name))
	}
	return result
}

func (d *Daemon) recoverBrowserDelegateWorkspace(ns *browserDelegateNamespace, name string) error {
	intent, err := browserDelegateCleanupIntent(ns, name)
	if err != nil {
		return err
	}
	var entry unix.Stat_t
	statErr := unix.Fstatat(int(ns.dir.Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW)
	if statErr != nil && !(intent != nil && errors.Is(statErr, unix.ENOENT)) {
		return errors.New("browser callback: owned workspace unavailable")
	}
	var workspace *os.File
	var owner browserDelegateWorkspaceOwner
	if statErr == nil {
		workspace, err = openBrowserDelegateChild(ns.dir, name)
		if err != nil {
			return err
		}
		defer workspace.Close()
		if _, err := browserDelegatePrivateStat(int(workspace.Fd()), unix.S_IFDIR, 0700); err != nil {
			return err
		}
		if err := unix.Flock(int(workspace.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
			if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
				return nil
			}
			return errors.New("browser callback: lifetime lock inspection failed")
		}
		if intent == nil {
			if err := readBrowserDelegateOwner(workspace, &owner); err != nil {
				return err
			}
		}
	}
	if intent != nil {
		owner = *intent
	}
	store, ok := d.cfg.Store.(browserDelegateWorkspaceStore)
	if !ok {
		return errors.New("browser callback: durable ownership unavailable")
	}
	run, err := store.browserDelegateWorkspaceRun(owner.RunID)
	if err != nil || run == nil || run.ID != owner.RunID || run.Role != "browser_executor" || run.Kind != runtime.RunAgent || !run.Status.Terminal() {
		return errors.New("browser callback: unknown or active Run workspace preserved")
	}
	if workspace == nil {
		if !validBrowserDelegateWorkspaceOwner(owner) {
			return errors.New("browser callback: invalid cleanup intent")
		}
		audit := browserDelegateWorkspaceAuditFor(owner, "recovery", "planned")
		if err := store.auditBrowserDelegateWorkspace(audit); err != nil {
			return errors.New("browser callback: planned audit unavailable")
		}
		audit.Phase = "completed"
		if err := store.auditBrowserDelegateWorkspace(audit); err != nil {
			return errors.New("browser callback: completed audit unavailable; cleanup intent preserved")
		}
		return removeBrowserDelegateCleanupIntent(ns, name, owner)
	}
	return d.removeBrowserDelegateWorkspace(ns, name, workspace, owner, "recovery")
}

func validBrowserDelegateWorkspaceOwner(owner browserDelegateWorkspaceOwner) bool {
	return owner.Version == 1 && owner.Role == "browser_executor" && validBrowserDelegateRunID(owner.RunID) && owner.Device != 0 && owner.Inode != 0 && owner.RootDevice != 0 && owner.RootInode != 0 && owner.AuditAfter >= 0
}

// The namespace-side intent survives removal of root, .owner and the workspace
// itself. Its exact inode binding makes every destructive cleanup step resumable
// without adopting incomplete creation or a substituted empty directory.
func browserDelegateCleanupIntent(ns *browserDelegateNamespace, name string) (*browserDelegateWorkspaceOwner, error) {
	intentName := "d-" + name[2:]
	var st unix.Stat_t
	err := unix.Fstatat(int(ns.dir.Fd()), intentName, &st, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("browser callback: cleanup intent unavailable")
	}
	var owner browserDelegateWorkspaceOwner
	if err := readBrowserDelegateMetadata(ns.dir, intentName, &owner); err != nil {
		return nil, err
	}
	if !validBrowserDelegateWorkspaceOwner(owner) {
		return nil, errors.New("browser callback: invalid cleanup intent")
	}
	return &owner, nil
}

func removeBrowserDelegateCleanupIntent(ns *browserDelegateNamespace, name string, owner browserDelegateWorkspaceOwner) error {
	intent, err := browserDelegateCleanupIntent(ns, name)
	if err != nil || intent == nil || *intent != owner {
		return errors.New("browser callback: cleanup intent substituted")
	}
	if err := unix.Unlinkat(int(ns.dir.Fd()), "d-"+name[2:], 0); err != nil {
		return errors.New("browser callback: cleanup intent removal failed")
	}
	return nil
}

// The callback root may contain provider files, but links and special files are
// never cleanup authority. Inspect the whole tree before the planned audit and
// repeat descriptor/entry identity checks while deleting; no RemoveAll follows
// pathnames out of the pinned workspace or adopts a replacement root.
func inspectBrowserDelegateTree(dir *os.File, remove bool) error {
	remaining := 4096
	return inspectBrowserDelegateTreeAt(dir, remove, 0, &remaining)
}

func inspectBrowserDelegateTreeAt(dir *os.File, remove bool, depth int, remaining *int) error {
	if depth > 32 {
		return errors.New("browser callback: root depth bound exceeded")
	}
	var parentStat unix.Stat_t
	if err := unix.Fstat(int(dir.Fd()), &parentStat); err != nil {
		return errors.New("browser callback: root metadata unavailable")
	}
	names, err := browserDelegateNames(dir, *remaining)
	if err != nil {
		return err
	}
	*remaining -= len(names)
	for _, name := range names {
		var st unix.Stat_t
		if err := unix.Fstatat(int(dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return errors.New("browser callback: root entry unavailable")
		}
		kind := uint32(st.Mode) & unix.S_IFMT
		if st.Dev != parentStat.Dev || st.Uid != uint32(os.Getuid()) || uint32(st.Mode)&0022 != 0 || (kind != unix.S_IFREG && kind != unix.S_IFDIR) || (kind == unix.S_IFREG && st.Nlink != 1) {
			return errors.New("browser callback: unsafe root entry preserved")
		}
		flags := 0
		if kind == unix.S_IFDIR {
			child, err := openBrowserDelegateChild(dir, name)
			if err != nil {
				return err
			}
			var opened unix.Stat_t
			err = unix.Fstat(int(child.Fd()), &opened)
			if err == nil && (opened.Dev != st.Dev || opened.Ino != st.Ino) {
				err = errors.New("browser callback: root entry substituted")
			}
			if err == nil {
				err = inspectBrowserDelegateTreeAt(child, remove, depth+1, remaining)
			}
			child.Close()
			if err != nil {
				return err
			}
			flags = unix.AT_REMOVEDIR
		}
		if err := browserDelegateSameEntry(dir, name, st); err != nil {
			return err
		}
		if remove {
			if err := unix.Unlinkat(int(dir.Fd()), name, flags); err != nil {
				return errors.New("browser callback: root removal failed")
			}
		}
	}
	return nil
}

func (d *Daemon) removeBrowserDelegateWorkspace(ns *browserDelegateNamespace, name string, workspace *os.File, owner browserDelegateWorkspaceOwner, reason string) (result error) {
	store, ok := d.cfg.Store.(browserDelegateWorkspaceStore)
	if !ok {
		return errors.New("browser callback: durable audit unavailable")
	}
	st, err := browserDelegatePrivateStat(int(workspace.Fd()), unix.S_IFDIR, 0700)
	if err != nil {
		return err
	}
	intent, err := browserDelegateCleanupIntent(ns, name)
	if err != nil {
		return err
	}
	if !validBrowserDelegateWorkspaceOwner(owner) || owner.Device != uint64(st.Dev) || owner.Inode != uint64(st.Ino) || (intent != nil && *intent != owner) {
		return errors.New("browser callback: workspace binding substituted")
	}
	var recorded browserDelegateWorkspaceOwner
	var ownerEntry unix.Stat_t
	ownerErr := unix.Fstatat(int(workspace.Fd()), ".owner", &ownerEntry, unix.AT_SYMLINK_NOFOLLOW)
	if ownerErr == nil {
		if err := readBrowserDelegateOwner(workspace, &recorded); err != nil || recorded != owner {
			return errors.New("browser callback: ownership metadata substituted")
		}
	} else if intent == nil || !errors.Is(ownerErr, unix.ENOENT) {
		return errors.New("browser callback: ownership metadata missing")
	}
	if err := browserDelegateSameEntry(ns.dir, name, st); err != nil {
		return err
	}
	names, err := browserDelegateNames(workspace, 4)
	if err != nil {
		return err
	}
	var socket *unix.Stat_t
	for _, name := range names {
		switch name {
		case ".owner", "root":
		case "mcp.sock":
			var s unix.Stat_t
			if err := unix.Fstatat(int(workspace.Fd()), name, &s, unix.AT_SYMLINK_NOFOLLOW); err != nil || s.Uid != uint32(os.Getuid()) || uint32(s.Mode)&unix.S_IFMT != unix.S_IFSOCK || uint32(s.Mode)&07777 != 0600 || s.Nlink != 1 {
				return errors.New("browser callback: unsafe socket preserved")
			}
			socket = &s
		default:
			return errors.New("browser callback: unknown workspace entry preserved")
		}
	}
	var root *os.File
	var rootStat unix.Stat_t
	rootErr := unix.Fstatat(int(workspace.Fd()), "root", &rootStat, unix.AT_SYMLINK_NOFOLLOW)
	if rootErr == nil {
		root, err = openBrowserDelegateChild(workspace, "root")
		if err != nil {
			return err
		}
		defer root.Close()
		rootStat, err = browserDelegatePrivateStat(int(root.Fd()), unix.S_IFDIR, 0700)
		if err != nil {
			return err
		}
		if owner.RootDevice != uint64(rootStat.Dev) || owner.RootInode != uint64(rootStat.Ino) {
			return errors.New("browser callback: root binding substituted")
		}
		if err := inspectBrowserDelegateTree(root, false); err != nil {
			return err
		}
		if err := browserDelegateSameEntry(workspace, "root", rootStat); err != nil {
			return err
		}
	} else if intent == nil || !errors.Is(rootErr, unix.ENOENT) {
		return errors.New("browser callback: root missing without cleanup intent")
	}
	audit := browserDelegateWorkspaceAuditFor(owner, reason, "planned")
	if err := store.auditBrowserDelegateWorkspace(audit); err != nil {
		return errors.New("browser callback: planned audit unavailable; workspace preserved")
	}
	defer func() {
		audit.Phase = "completed"
		if result != nil {
			audit.Phase = "failed"
		}
		if err := store.auditBrowserDelegateWorkspace(audit); err != nil {
			result = errors.Join(result, errors.New("browser callback: cleanup outcome audit unavailable; intent preserved"))
			return
		}
		if result == nil {
			result = removeBrowserDelegateCleanupIntent(ns, name, owner)
		}
	}()
	// Reopen the namespace by its canonical name before any destructive action.
	// The manifest's inode binding also detects replacement across daemon lives.
	current, err := openBrowserDelegateDirectory(ns.path)
	if err != nil {
		return err
	}
	currentStat, err := browserDelegatePrivateStat(int(current.Fd()), unix.S_IFDIR, 0700)
	current.Close()
	if err != nil || uint64(currentStat.Dev) != ns.owner.Device || uint64(currentStat.Ino) != ns.owner.Inode {
		return errors.New("browser callback: namespace substituted")
	}
	if err := browserDelegateSameEntry(ns.dir, name, st); err != nil {
		return err
	}
	if intent == nil {
		if err := writeBrowserDelegateMetadata(ns.dir, "d-"+name[2:], owner); err != nil {
			return err
		}
	}
	if root != nil {
		if err := browserDelegateSameEntry(workspace, "root", rootStat); err != nil {
			return err
		}
		if err := inspectBrowserDelegateTree(root, true); err != nil {
			return err
		}
	}
	if socket != nil {
		if err := browserDelegateSameEntry(workspace, "mcp.sock", *socket); err != nil {
			return err
		}
		if err := unix.Unlinkat(int(workspace.Fd()), "mcp.sock", 0); err != nil {
			return errors.New("browser callback: socket removal failed")
		}
	}
	if root != nil {
		if err := browserDelegateSameEntry(workspace, "root", rootStat); err != nil {
			return err
		}
		if err := unix.Unlinkat(int(workspace.Fd()), "root", unix.AT_REMOVEDIR); err != nil {
			return errors.New("browser callback: root removal failed")
		}
	}
	if ownerErr == nil {
		if err := readBrowserDelegateOwner(workspace, &recorded); err != nil || recorded != owner {
			return errors.New("browser callback: ownership metadata substituted")
		}
		if err := unix.Unlinkat(int(workspace.Fd()), ".owner", 0); err != nil {
			return errors.New("browser callback: ownership removal failed")
		}
	}
	if err := browserDelegateSameEntry(ns.dir, name, st); err != nil {
		return err
	}
	if err := unix.Unlinkat(int(ns.dir.Fd()), name, unix.AT_REMOVEDIR); err != nil {
		return errors.New("browser callback: workspace removal failed")
	}
	return nil
}

func (d *Daemon) validateBrowserDelegateWorkspace(dir, runID string) error {
	ns, err := d.openBrowserDelegateNamespace(false)
	if err != nil {
		return err
	}
	if ns == nil {
		return errors.New("browser callback: namespace disappeared")
	}
	defer ns.dir.Close()
	name := filepath.Base(dir)
	if filepath.Dir(dir) != ns.path || !validBrowserDelegateWorkspaceName(name) {
		return errors.New("browser callback: workspace path substituted")
	}
	workspace, err := openBrowserDelegateChild(ns.dir, name)
	if err != nil {
		return err
	}
	defer workspace.Close()
	st, err := browserDelegatePrivateStat(int(workspace.Fd()), unix.S_IFDIR, 0700)
	if err != nil {
		return err
	}
	var owner browserDelegateWorkspaceOwner
	if err := readBrowserDelegateOwner(workspace, &owner); err != nil {
		return err
	}
	if !validBrowserDelegateWorkspaceOwner(owner) || owner.RunID != runID || owner.Device != uint64(st.Dev) || owner.Inode != uint64(st.Ino) {
		return errors.New("browser callback: workspace binding substituted")
	}
	if err := browserDelegateSameEntry(ns.dir, name, st); err != nil {
		return err
	}
	root, err := openBrowserDelegateChild(workspace, "root")
	if err != nil {
		return err
	}
	defer root.Close()
	rootStat, err := browserDelegatePrivateStat(int(root.Fd()), unix.S_IFDIR, 0700)
	if err != nil {
		return err
	}
	if owner.RootDevice != uint64(rootStat.Dev) || owner.RootInode != uint64(rootStat.Ino) {
		return errors.New("browser callback: root binding substituted")
	}
	if err := browserDelegateSameEntry(workspace, "root", rootStat); err != nil {
		return err
	}
	var socket unix.Stat_t
	if err := unix.Fstatat(int(workspace.Fd()), "mcp.sock", &socket, unix.AT_SYMLINK_NOFOLLOW); err != nil || socket.Uid != uint32(os.Getuid()) || uint32(socket.Mode)&unix.S_IFMT != unix.S_IFSOCK || uint32(socket.Mode)&07777 != 0600 || socket.Nlink != 1 {
		return errors.New("browser callback: unsafe callback socket")
	}
	return nil
}
