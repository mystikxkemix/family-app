package api

import (
	"context"
	"sync"
	"time"

	"familyapp/internal/arr"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// A release search can take minutes, and a proxy in front of the server cuts
// long answers. So it runs in the background: the request waits a while, then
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

// searchJob is a running or finished search. releases, err and finishedAt are
// written before done is closed.
type searchJob struct {
	done       chan struct{}
	releases   []arr.MediaRelease
	err        error
	finishedAt time.Time
}

func (j *searchJob) expired() bool {
	select {
	case <-j.done:
		return time.Since(j.finishedAt) >= searchKept
	default:
		return false
	}
}

type searchJobs struct {
	// ctx is cancelled when the server closes.
	ctx     context.Context
	cancel  context.CancelFunc
	running sync.WaitGroup

	mu     sync.Mutex
	jobs   map[searchKey]*searchJob
	closed bool
}

func newSearchJobs() *searchJobs {
	ctx, cancel := context.WithCancel(context.Background())
	return &searchJobs{ctx: ctx, cancel: cancel, jobs: map[searchKey]*searchJob{}}
}

// join returns the search of a key, starting it when there is none.
func (s *searchJobs) join(key searchKey, search func(context.Context) ([]arr.MediaRelease, error)) *searchJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Results nobody came back for are dropped.
	for other, job := range s.jobs {
		if job.expired() {
			delete(s.jobs, other)
		}
	}
	if job := s.jobs[key]; job != nil {
		return job
	}
	job := &searchJob{done: make(chan struct{})}
	if s.closed {
		job.err = context.Canceled
		close(job.done)
		return job
	}
	s.jobs[key] = job
	s.running.Add(1)
	go func() {
		defer s.running.Done()
		ctx, cancel := context.WithTimeout(s.ctx, searchLimit)
		defer cancel()
		job.releases, job.err = search(ctx)
		job.finishedAt = time.Now()
		close(job.done)
	}()
	return job
}

// forget drops a search once its result is given, so the next one is new.
func (s *searchJobs) forget(key searchKey, job *searchJob) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jobs[key] == job {
		delete(s.jobs, key)
	}
}

// close stops the running searches and waits for them.
func (s *searchJobs) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	s.running.Wait()
}
