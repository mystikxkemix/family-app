package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"familyapp/internal/arr"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// A release search (or a Jellyfin fix) can take minutes, and a proxy in front
// of the server cuts long answers. So it runs in the background: the request waits a while, then
// answers 202, and the client sends the same request again.

var (
	// searchWait is how long a request waits before it answers 202.
	searchWait = 15 * time.Second
	// searchLimit stops a search that never ends.
	searchLimit = arr.ReleaseTimeout
	// searchKept is how long a result waits for the next request.
	searchKept = 2 * time.Minute
)

// searchKey is one search: requests with the same key share it. Season and
// episode are -1 when not asked.
type searchKey struct {
	household bson.ObjectID
	media     bson.ObjectID
	season    int
	episode   int
}

// job is a running or finished background task. value, err and finishedAt are
// written before done is closed.
type job[V any] struct {
	done       chan struct{}
	value      V
	err        error
	finishedAt time.Time
}

func (j *job[V]) expired() bool {
	select {
	case <-j.done:
		return time.Since(j.finishedAt) >= searchKept
	default:
		return false
	}
}

// jobs runs the slow tasks whose answer may be a 202 (release searches,
// Jellyfin fixes).
type jobs[K comparable, V any] struct {
	// limit stops a task that never ends.
	limit time.Duration
	// ctx is cancelled when the server closes.
	ctx     context.Context
	cancel  context.CancelFunc
	running sync.WaitGroup

	mu     sync.Mutex
	byKey  map[K]*job[V]
	closed bool
}

func newJobs[K comparable, V any](limit time.Duration) *jobs[K, V] {
	ctx, cancel := context.WithCancel(context.Background())
	return &jobs[K, V]{limit: limit, ctx: ctx, cancel: cancel, byKey: map[K]*job[V]{}}
}

// join returns the task of a key, starting it when there is none.
func (s *jobs[K, V]) join(key K, run func(context.Context) (V, error)) *job[V] {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Results nobody came back for are dropped.
	for other, task := range s.byKey {
		if task.expired() {
			delete(s.byKey, other)
		}
	}
	if task := s.byKey[key]; task != nil {
		return task
	}
	task := &job[V]{done: make(chan struct{})}
	if s.closed {
		task.err = context.Canceled
		close(task.done)
		return task
	}
	s.byKey[key] = task
	s.running.Add(1)
	go func() {
		defer s.running.Done()
		ctx, cancel := context.WithTimeout(s.ctx, s.limit)
		defer cancel()
		task.value, task.err = run(ctx)
		task.finishedAt = time.Now()
		close(task.done)
	}()
	return task
}

// wait waits for a task. It returns true when the result can be given (the
// task is then forgotten, so the next one is new). Otherwise the request is
// over: it answered 202 with pending, or the client left (the task goes on).
func (s *jobs[K, V]) wait(w http.ResponseWriter, r *http.Request, key K, task *job[V], pending any) bool {
	timer := time.NewTimer(searchWait)
	defer timer.Stop()
	select {
	case <-task.done:
	case <-timer.C:
		writeJSON(w, http.StatusAccepted, pending)
		return false
	case <-r.Context().Done():
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byKey[key] == task {
		delete(s.byKey, key)
	}
	return true
}

// close stops the running tasks and waits for them.
func (s *jobs[K, V]) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	s.running.Wait()
}
