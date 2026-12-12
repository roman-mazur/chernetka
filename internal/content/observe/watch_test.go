package observe

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"rmazur.io/chernetka/internal/content"
)

const (
	testDebounce = 10 * time.Millisecond
	testTimeout  = 5 * time.Second
)

func TestFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	updates := newObserver(t).File(ctx, p, testDebounce)

	// The subtests are the steps changing the same file.
	t.Run("not existing", func(t *testing.T) {
		u := receive(t, updates)
		if !errors.Is(u.Error, fs.ErrNotExist) || u.Doc != nil {
			t.Fatalf("not exists error expected, got %+v", u)
		}
	})
	t.Run("create", func(t *testing.T) {
		writeFile(t, p, "first")
		waitForText(t, updates, "first")
	})
	t.Run("write", func(t *testing.T) {
		writeFile(t, p, "second\nline")
		waitForText(t, updates, "second\nline")
	})
	t.Run("replace", func(t *testing.T) {
		writeFile(t, p+".tmp", "third")
		if err := os.Rename(p+".tmp", p); err != nil {
			t.Fatal(err)
		}
		waitForText(t, updates, "third")
	})
	t.Run("edit and save", func(t *testing.T) {
		writeFile(t, p, "fourth")
		doc := waitForText(t, updates, "fourth")
		m, ok := doc.(content.Mutable)
		if !ok {
			t.Fatalf("%T is not mutable", doc)
		}
		m.Update(0, content.TextLine("saved"))
		fp, err := content.Save(m, p)
		if err != nil {
			t.Fatal(err)
		}

		// The own save is recognized by the fingerprint.
		if got := originFingerprint(t, waitForText(t, updates, "saved")); got != fp {
			t.Errorf("fingerprint %q, want the saved one %q", got, fp)
		}
		if got := originFingerprint(t, doc); got == fp {
			t.Error("the edit changed the origin fingerprint")
		}
	})
	t.Run("remove", func(t *testing.T) {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		waitForNotExist(t, updates)
	})
	t.Run("create again", func(t *testing.T) {
		writeFile(t, p, "fifth")
		waitForText(t, updates, "fifth")
	})
	t.Run("rename away", func(t *testing.T) {
		if err := os.Rename(p, p+".bak"); err != nil {
			t.Fatal(err)
		}
		waitForNotExist(t, updates)
	})
	t.Run("cancel", func(t *testing.T) {
		cancel()
		waitForClose(t, updates)
	})
}

func TestFile_InitialRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	writeFile(t, p, "text")
	u := receive(t, newObserver(t).File(t.Context(), p, testDebounce))
	if u.Error != nil {
		t.Fatal(u.Error)
	}
	if got := textOf(u.Doc); got != "text" {
		t.Errorf("got %q", got)
	}
}

func TestFile_AlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	o := newObserver(t)
	p := filepath.Join(t.TempDir(), "test.txt")
	// Repeated, because select chooses randomly between the trigger and the cancellation.
	for range 50 {
		if u, open := <-o.File(ctx, p, testDebounce); open {
			t.Fatalf("got %+v, want a closed channel", u)
		}
	}
}

func TestFile_SameFileTwice(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	writeFile(t, p, "first")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	o := newObserver(t)
	u1, u2 := o.File(ctx, p, testDebounce), o.File(t.Context(), p, testDebounce)
	doc1 := waitForText(t, u1, "first")
	doc2 := waitForText(t, u2, "first")

	doc1.(content.Mutable).Update(0, content.TextLine("edited"))
	if got := textOf(doc2); got != "first" {
		t.Errorf("the edit of one document changed the other one: %q", got)
	}

	// Cancelling one subscription does not affect the other one.
	cancel()
	waitForClose(t, u1)
	writeFile(t, p, "second")
	waitForText(t, u2, "second")
}

func TestReloadFile_KeepsLatest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	ch := make(chan Update, 1)
	for _, text := range []string{"first", "second"} {
		writeFile(t, p, text)
		reloadFile(ch, p, readResult{})
	}
	if got := textOf(receive(t, ch).Doc); got != "second" {
		t.Errorf("got %q", got)
	}
	if len(ch) != 0 {
		t.Error("the replaced update is still in the channel")
	}
}

func TestReloadFile_Unchanged(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	ch := make(chan Update, 1)
	noUpdate := func(t *testing.T) {
		t.Helper()
		if len(ch) != 0 {
			t.Errorf("the same result is delivered again: %+v", <-ch)
		}
	}

	// A file that does not exist yet reports the same error every time it's read.
	last := reloadFile(ch, p, readResult{})
	if u := receive(t, ch); !errors.Is(u.Error, fs.ErrNotExist) {
		t.Fatalf("got %+v, want a not exists error", u)
	}
	last = reloadFile(ch, p, last)
	noUpdate(t)

	writeFile(t, p, "text")
	last = reloadFile(ch, p, last)
	if got := receive(t, ch); originFingerprint(t, got.Doc) != last.fp || textOf(got.Doc) != "text" {
		t.Errorf("got %+v, want the text with the fingerprint %q", got, last.fp)
	}
	last = reloadFile(ch, p, last)
	noUpdate(t)

	// After an error, the same text is delivered again: the error replaced it.
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	last = reloadFile(ch, p, last)
	if u := receive(t, ch); !errors.Is(u.Error, fs.ErrNotExist) {
		t.Errorf("got %+v, want a not exists error", u)
	}
	writeFile(t, p, "text")
	reloadFile(ch, p, last)
	if got := textOf(receive(t, ch).Doc); got != "text" {
		t.Errorf("got %q", got)
	}
}

// The error of a file that does not exist is delivered once, though the file is read again
// when the watch starts.
func TestFile_NotExistingOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	ch := newObserver(t).File(t.Context(), p, testDebounce)
	if u := receive(t, ch); !errors.Is(u.Error, fs.ErrNotExist) {
		t.Fatalf("got %+v, want a not exists error", u)
	}
	select {
	case u := <-ch:
		t.Errorf("got another update %+v", u)
	case <-time.After(10 * testDebounce):
	}
	writeFile(t, p, "created")
	waitForText(t, ch, "created")
}

// The file is read even if it cannot be watched, and the error is delivered after the text,
// without replacing it.
func TestObserveFile_WatchError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	writeFile(t, p, "text")

	o := &Observer{watchErr: errors.New("cannot watch")}
	ch := make(chan Update, 1)
	go o.observeFile(t.Context(), ch, p, testDebounce)

	if u := receive(t, ch); u.Error != nil || textOf(u.Doc) != "text" {
		t.Errorf("got %+v, want the text first", u)
	}
	if u := receive(t, ch); u.Error != o.watchErr || u.Doc != nil {
		t.Errorf("got %+v, want the watch error", u)
	}
	waitForClose(t, ch)
}

// A subscription that cannot be watched ends when it's cancelled, even if the text is not
// received: the watch error is not sent then.
func TestObserveFile_WatchErrorNotReceived(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	writeFile(t, p, "text")
	o := &Observer{watchErr: errors.New("cannot watch"), done: make(chan struct{})}

	cancelOrClose := map[string]func(cancel context.CancelFunc){
		"cancel": func(cancel context.CancelFunc) { cancel() },
		"close":  func(context.CancelFunc) { _ = o.Close() },
	}
	for name, stop := range cancelOrClose {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ch := make(chan Update, 1)
			returned := make(chan struct{})
			go func() {
				defer close(returned)
				o.observeFile(ctx, ch, p, testDebounce)
			}()
			for len(ch) == 0 { // The text is sent, and the error waits for it to be received.
				time.Sleep(time.Millisecond)
			}
			stop(cancel)
			select {
			case <-returned:
			case <-time.After(testTimeout):
				t.Fatal("observeFile did not return")
			}
			if u := <-ch; textOf(u.Doc) != "text" {
				t.Errorf("got %+v, want the text", u)
			}
		})
	}
}

// The file is read again when the watch starts, but the same text is not delivered twice.
func TestFile_NoDuplicateInitialUpdate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	writeFile(t, p, "text")
	ch := newObserver(t).File(t.Context(), p, testDebounce)
	receive(t, ch)
	select {
	case u := <-ch:
		t.Errorf("got another update %+v", u)
	case <-time.After(10 * testDebounce):
	}
}

func TestFile_Directory(t *testing.T) {
	if u := receive(t, newObserver(t).File(t.Context(), t.TempDir(), testDebounce)); !errors.Is(u.Error, ErrNotRegular) {
		t.Errorf("got %+v, want ErrNotRegular", u)
	}
}

func TestFile_RelativePath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeFile(t, "test.txt", "first")
	updates := newObserver(t).File(t.Context(), "test.txt", testDebounce)
	// The working directory is changed before the first read, and stays changed for the next ones.
	t.Chdir(t.TempDir())
	waitForText(t, updates, "first")
	writeFile(t, filepath.Join(dir, "test.txt"), "second")
	waitForText(t, updates, "second")
}

func TestObserver_Close(t *testing.T) {
	dir := t.TempDir()
	o := newObserver(t)
	var subs []<-chan Update
	for _, name := range []string{"a.txt", "b.txt"} {
		p := filepath.Join(dir, name)
		writeFile(t, p, name)
		ch := o.File(t.Context(), p, testDebounce)
		waitForText(t, ch, name)
		subs = append(subs, ch)
	}
	for range 2 { // The second call is no-op.
		if err := o.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, ch := range subs {
		waitForClose(t, ch)
	}
	for range 50 {
		if u, open := <-o.File(t.Context(), filepath.Join(dir, "a.txt"), testDebounce); open {
			t.Fatalf("got %+v after Close, want a closed channel", u)
		}
	}
}

// Closing the Observer while a subscription starts is not reported as a failure to watch.
func TestObserver_CloseWhileStarting(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	writeFile(t, p, "text")
	o := newObserver(t)
	if err := o.Close(); err != nil {
		t.Fatal(err)
	}
	for range 50 {
		ch := make(chan Update, 1)
		o.observeFile(t.Context(), ch, p, testDebounce) // File has checked it before Close.
		if u := <-ch; u.Error != nil {
			t.Fatal(u.Error)
		}
	}
}

func TestObserver_Independent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	writeFile(t, p, "first")
	o1, o2 := newObserver(t), newObserver(t)
	u1, u2 := o1.File(t.Context(), p, testDebounce), o2.File(t.Context(), p, testDebounce)
	waitForText(t, u1, "first")
	waitForText(t, u2, "first")

	if err := o1.Close(); err != nil {
		t.Fatal(err)
	}
	waitForClose(t, u1)
	writeFile(t, p, "second")
	waitForText(t, u2, "second")
}

// The zero Observer starts no watcher, so it works in a synctest bubble.
func TestObserver_Zero(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.txt")
	writeFile(t, p, "text")
	synctest.Test(t, func(t *testing.T) {
		var o Observer
		ch := o.File(t.Context(), p, testDebounce)
		u := receive(t, ch)
		if u.Error != nil {
			t.Fatal(u.Error)
		}
		if got := textOf(u.Doc); got != "text" {
			t.Errorf("got %q", got)
		}
		waitForClose(t, ch)
		if err := o.Close(); err != nil {
			t.Error(err)
		}
	})
}

func newObserver(t *testing.T) *Observer {
	t.Helper()
	o := NewObserver(nil)
	t.Cleanup(func() { _ = o.Close() })
	return o
}

func TestStartWatch(t *testing.T) {
	failing := func(failures int) (start func() (func(), error), calls *int) {
		calls = new(int)
		return func() (func(), error) {
			if *calls++; *calls <= failures {
				return nil, os.ErrNotExist
			}
			return func() {}, nil
		}, calls
	}

	t.Run("retried while the directory exists", func(t *testing.T) {
		start, calls := failing(2)
		if _, err := startWatch(t.Context(), nil, t.TempDir(), 0, start); err != nil {
			t.Fatal(err)
		}
		if *calls != 3 {
			t.Errorf("started %d times, want 3", *calls)
		}
	})
	t.Run("limited", func(t *testing.T) {
		start, calls := failing(watchAttempts)
		if _, err := startWatch(t.Context(), nil, t.TempDir(), 0, start); err == nil {
			t.Error("no error")
		}
		if *calls != watchAttempts {
			t.Errorf("started %d times, want %d", *calls, watchAttempts)
		}
	})
	t.Run("missing directory", func(t *testing.T) {
		start, calls := failing(1)
		if _, err := startWatch(t.Context(), nil, filepath.Join(t.TempDir(), "missing"), 0, start); err == nil {
			t.Error("no error")
		}
		if *calls != 1 {
			t.Errorf("started %d times, want once", *calls)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		start, calls := failing(1)
		if _, err := startWatch(ctx, nil, t.TempDir(), time.Hour, start); err == nil {
			t.Error("no error")
		}
		if *calls != 1 {
			t.Errorf("started %d times, want once", *calls)
		}
	})
}

func receive(t *testing.T, ch <-chan Update) Update {
	t.Helper()
	select {
	case u, open := <-ch:
		if !open {
			t.Fatal("the channel is closed")
		}
		return u
	case <-time.After(testTimeout):
		t.Fatal("no update received")
	}
	panic("unreachable")
}

// waitForText skips the other updates: a file may be read while it's being written.
func waitForText(t *testing.T, ch <-chan Update, want string) content.Document {
	t.Helper()
	var last Update
	timeout := time.After(testTimeout)
	for {
		select {
		case u, open := <-ch:
			if !open {
				t.Fatalf("the channel is closed, want %q, the last update is %+v", want, last)
			}
			if last = u; u.Doc != nil && textOf(u.Doc) == want {
				return u.Doc
			}
		case <-timeout:
			t.Fatalf("%q is not received, the last update is %+v", want, last)
		}
	}
}

// waitForNotExist skips the other updates: a file may be read before it's removed.
func waitForNotExist(t *testing.T, ch <-chan Update) {
	t.Helper()
	var last Update
	timeout := time.After(testTimeout)
	for {
		select {
		case u, open := <-ch:
			if !open {
				t.Fatalf("the channel is closed, want a not exists error, the last update is %+v", last)
			}
			if last = u; errors.Is(u.Error, fs.ErrNotExist) {
				return
			}
		case <-timeout:
			t.Fatalf("no not exists error, the last update is %+v", last)
		}
	}
}

func waitForClose(t *testing.T, ch <-chan Update) {
	t.Helper()
	timeout := time.After(testTimeout)
	for {
		select {
		case _, open := <-ch:
			if !open {
				return
			}
		case <-timeout:
			t.Fatal("the channel is not closed")
		}
	}
}

func textOf(doc content.Document) string {
	if doc == nil {
		return ""
	}
	s := content.Sprint(doc, 0, doc.Len())
	return s[:len(s)-1] // Sprint terminates the last line.
}

func originFingerprint(t *testing.T, doc content.Document) string {
	t.Helper()
	f, ok := doc.(content.Fingerprint)
	if !ok {
		t.Fatalf("%T does not provide a fingerprint", doc)
	}
	return f.OriginFingerprint()
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
