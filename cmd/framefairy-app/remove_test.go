package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine"
)

// A job that will not stop when it is told to, which is what a render in
// the middle of an ffmpeg run looks like: the process has to finish
// writing before the job can end.
func stubbornJob(release <-chan struct{}) func(context.Context, *engine.Project) (string, error) {
	return func(ctx context.Context, p *engine.Project) (string, error) {
		<-ctx.Done()
		<-release
		return "", engine.ErrCancelled
	}
}

func anEpisodeWithWork(t *testing.T) (*FrameFairy, string, string) {
	t.Helper()
	s, eps := memoryLibrary(t, "ep.mp4")
	source := eps[0]
	work := engine.WorkDir(source)
	if err := afero.WriteFile(s.store.files, filepath.Join(work, "logs", "clips.json"),
		[]byte(`{"source":"ep.mp4","clips":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s.jobs = newQueue(s.store, func(JobUpdate) {}, func(string) {})
	logJobsOnFailure(t, s.jobs)
	return s, source, work
}

// Removing an episode and its work while something is still running on it
// must not delete the folder out from under that job.
//
// The job carries on writing after the folder is gone, so the folder comes
// back, and an episode the user removed leaves a folder behind with a
// partial transcript in it. Worse, the app keeps working on an episode
// that is no longer in the library.
//
// The removal gives the job stopWait, fifteen seconds, which pass on the
// fake clock of a synctest bubble in no time.
func TestAnEpisodeIsNotDeletedUnderARunningJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, source, work := anEpisodeWithWork(t)
		release := make(chan struct{})
		defer close(release)

		s.jobs.add(source, "render", "Render", stubbornJob(release))
		waitForRunning(t, s, source)

		err := s.RemoveEpisode(source, true)
		if err == nil {
			t.Error("the episode was removed while a job was still running on it")
		}
		if _, statErr := s.store.files.Stat(work); os.IsNotExist(statErr) {
			t.Error("the work folder was deleted while a job was still running on it")
		}
		if !s.store.Known(source) {
			t.Error("the episode was taken out of the library while a job was still running on it")
		}
	})
}

// The same call, once nothing is running, does what it says.
func TestAnEpisodeWithNothingRunningIsRemovedWithItsWork(t *testing.T) {
	s, source, work := anEpisodeWithWork(t)
	if err := s.RemoveEpisode(source, true); err != nil {
		t.Fatalf("removing a quiet episode: %v", err)
	}
	if _, err := s.store.files.Stat(work); !os.IsNotExist(err) {
		t.Error("the work folder is still there")
	}
	if s.store.Known(source) {
		t.Error("the episode is still in the library")
	}
	if _, err := s.store.files.Stat(source); err != nil {
		t.Error("the episode file itself was deleted, which never happens")
	}
}

// A job that does stop when it is told to is waited for, and then the work
// goes. Cancelling is the normal case and must not turn into a refusal.
func TestARunningJobThatStopsIsWaitedFor(t *testing.T) {
	s, source, work := anEpisodeWithWork(t)
	s.jobs.add(source, "render", "Render", func(ctx context.Context, p *engine.Project) (string, error) {
		<-ctx.Done()
		return "", engine.ErrCancelled
	})
	waitForRunning(t, s, source)

	if err := s.RemoveEpisode(source, true); err != nil {
		t.Fatalf("removing an episode whose job stops: %v", err)
	}
	if _, err := s.store.files.Stat(work); !os.IsNotExist(err) {
		t.Error("the work folder is still there")
	}
}

// Removing an episode without its work never waits and never refuses: the
// files stay, so a job still running on them harms nothing.
func TestAnEpisodeIsAlwaysRemovedWhenItsWorkIsKept(t *testing.T) {
	s, source, work := anEpisodeWithWork(t)
	release := make(chan struct{})
	defer close(release)
	s.jobs.add(source, "render", "Render", stubbornJob(release))
	waitForRunning(t, s, source)

	if err := s.RemoveEpisode(source, false); err != nil {
		t.Fatalf("removing an episode and keeping its work: %v", err)
	}
	if _, err := s.store.files.Stat(work); err != nil {
		t.Error("the work folder was deleted, and it was meant to be kept")
	}
	if s.store.Known(source) {
		t.Error("the episode is still in the library")
	}
}

// waitForRunning waits until a job of a video runs, told by the queue as
// it starts.
func waitForRunning(t *testing.T, s *FrameFairy, source string) {
	t.Helper()
	s.jobs.until(func(jobs []*Job) bool {
		return slices.ContainsFunc(jobs, func(j *Job) bool { return j.Episode == source && j.State == JobRunning })
	}, nil)
}

// waitForSettled waits until no job of an episode is queued or running,
// told by the queue the moment the last one ends. A job that never ends
// hangs the test until go test's own -timeout, which shows every goroutine.
func waitForSettled(t *testing.T, s *FrameFairy, source string) {
	t.Helper()
	s.jobs.until(func(jobs []*Job) bool {
		return !slices.ContainsFunc(jobs, func(j *Job) bool { return j.Episode == source && j.going() })
	}, nil)
}

// hearing puts a search in the queue that hears the episode until it is
// told to stop, and then takes a moment to save what it heard, the way a
// real one does. What it gives says when that save is done. It runs in a
// synctest bubble, whose clock is fake, so that moment costs no time and a
// removal that did not wait for it always finds the save not done.
func hearing(t *testing.T, s *FrameFairy, path string) *atomic.Bool {
	t.Helper()
	saved := new(atomic.Bool)
	// Whatever carries on is stopped before the test's folder goes.
	t.Cleanup(func() { s.jobs.cancelEpisode(path) })
	started := make(chan struct{})
	s.jobs.addSteps(path, engine.JobSearch, "Find clips", true, nil,
		func(ctx context.Context, p *engine.Project, host engine.Host) (string, error) {
			stepCtx, release, err := host.Turn(ctx, engine.StepHearing, nil)
			if err != nil {
				return "", engine.ErrCancelled
			}
			defer release()
			close(started)
			<-stepCtx.Done()
			// Long enough that a removal which did not wait would be seen.
			time.Sleep(20 * time.Millisecond) //nolint:forbidigo // synctest bubble
			saved.Store(true)
			return "", engine.ErrCancelled
		})
	<-started
	return saved
}

// Removing an episode while its search hears it. The search is stopped and
// waited for, and nothing of it is left running on an episode that is gone.
func TestRemovingAnEpisodeWhileItsSearchHears(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, source, work := anEpisodeWithWork(t)
		saved := hearing(t, s, source)
		if err := s.RemoveEpisode(source, true); err != nil {
			t.Fatalf("removing the episode: %v", err)
		}
		if !saved.Load() {
			t.Error("the work folder was removed before the search had saved what it heard")
		}
		if _, err := s.store.files.Stat(work); !os.IsNotExist(err) {
			t.Error("the work folder is still there")
		}
		// The removal waited for the search to stop, so nothing of the
		// video is left without anything more to wait for.
		for _, j := range s.jobs.list() {
			if j.Episode == source && j.going() {
				t.Errorf("%s is %s on an episode that was removed", j.Kind, j.State)
			}
		}
	})
}

// While an episode is being removed, and after it is gone, nothing new is
// queued for it, from however many places it is asked for, and the
// removal is not held up by any of it. Anything asked for comes back as a
// job that failed with the reason, so the interface hears why.
func TestNothingStartsOnAnEpisodeBeingRemoved(t *testing.T) {
	s, source, _ := anEpisodeWithWork(t)
	stop := make(chan struct{})
	var asked atomic.Int64
	asking := make(chan struct{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				// The way every call of the app queues work: it checks
				// that the episode is in the library, then queues.
				if s.store.Known(source) {
					s.jobs.add(source, "render", "Render", func(ctx context.Context, p *engine.Project) (string, error) {
						<-ctx.Done()
						return "", engine.ErrCancelled
					})
				}
				s.Search(source, engine.PlanRequest{To: 10, Count: 1, Min: 5}, "")
				s.jobs.list()
				if asked.Add(1) == 16 {
					close(asking)
				}
			}
		}()
	}
	// The removal starts once the goroutines have asked 16 times between
	// them, not after a guess at how long they take to get going.
	<-asking
	err := s.RemoveEpisode(source, true)
	close(stop)
	wg.Wait()
	if err != nil {
		t.Fatalf("removing an episode that work kept being asked for: %v", err)
	}
	waitForSettled(t, s, source)
	refused := 0
	for _, j := range s.jobs.list() {
		if j.Episode != source {
			continue
		}
		if j.State == JobQueued || j.State == JobRunning {
			t.Errorf("%s %s is %s after the episode was removed", j.ID, j.Kind, j.State)
		}
		if j.State == JobFailed && j.Error == "the video is being removed" {
			refused++
		}
	}
	t.Logf("%d asks refused while the episode was being removed", refused)
}

// Removing an episode and keeping its work stops its jobs as well, without
// waiting for them, so a removed episode does not go on holding the lane of
// hearing.
func TestARemovedEpisodeStopsHearing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, source, _ := anEpisodeWithWork(t)
		hearing(t, s, source)
		if err := s.RemoveEpisode(source, false); err != nil {
			t.Fatal(err)
		}
		// The search saves what it heard and ends, told by the queue. One
		// that never stops leaves everything in the bubble blocked, and
		// synctest fails the test at once.
		s.jobs.until(func(jobs []*Job) bool {
			return !slices.ContainsFunc(jobs, func(j *Job) bool {
				return j.Episode == source && j.Kind == engine.JobSearch && j.State == JobRunning
			})
		}, nil)
	})
}

// An episode added again after it was removed takes work again.
func TestAnEpisodeAddedAgainTakesWork(t *testing.T) {
	s, source, _ := anEpisodeWithWork(t)
	if err := s.RemoveEpisode(source, false); err != nil {
		t.Fatal(err)
	}
	if j := s.jobs.add(source, "render", "Render", nil); j.State != JobFailed {
		t.Errorf("work was queued for a removed episode: %s", j.State)
	}
	if _, err := s.store.AddEpisodes([]string{source}); err != nil {
		t.Fatal(err)
	}
	s.jobs.openEpisode(source)
	j := s.jobs.add(source, "render", "Render", func(ctx context.Context, p *engine.Project) (string, error) {
		return "", nil
	})
	if j.State == JobFailed {
		t.Errorf("an episode added again was refused: %s", j.Error)
	}
	// The job opens its log in the work folder as it starts. Left running,
	// it did so on a Mac in CI while the test's folder was being removed,
	// and the removal failed on a folder that was no longer empty.
	waitForSettled(t, s, source)
}

// measuringBy gives the service a measuring of the loudness whose every
// measuring is counted and, until the measuring is stopped, holds, and
// then writes the work folder the way the engine's does, so one that
// outlived a removal is seen in the folder.
func measuringBy(s *FrameFairy) *atomic.Int64 {
	started := new(atomic.Int64)
	s.levels = newMeasuring(s.store.machine, func(string) {})
	s.levels.measure = func(ctx context.Context, path string, _ engine.LevelsLook, _ func(float64)) error {
		started.Add(1)
		<-ctx.Done()
		return afero.WriteFile(s.store.files, filepath.Join(engine.WorkDir(path), "logs", "levels.json"), []byte("{}"), 0o644)
	}
	return started
}

// A video removed with its files while a job on it takes its time to
// stop, and its loudness asked for in the meantime, which the clip
// timeline does when it opens and whenever the loudness grows. The measuring of its loudness must not
// start again, because it would write the work folder back after the
// removal deleted it.
func TestTheWaveformAskedForDuringARemovalMeasuresNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, source, work := anEpisodeWithWork(t)
		started := measuringBy(s)
		release := make(chan struct{})
		s.jobs.add(source, "render", "Render", stubbornJob(release))
		waitForRunning(t, s, source)

		removed := make(chan error)
		go func() { removed <- s.RemoveEpisode(source, true) }()
		// The removal now waits for the job, on the bubble's clock, which
		// stands still while this goroutine runs.
		synctest.Wait()
		if _, err := s.loudness(source); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		close(release)
		if err := <-removed; err != nil {
			t.Fatalf("removing the video: %v", err)
		}
		// Quitting stops whatever is still measured, which then writes
		// what it has, the way the engine's measuring does.
		s.levels.shutDown()
		if n := started.Load(); n != 0 {
			t.Errorf("the loudness was measured %d times while the video was being removed", n)
		}
		if _, err := s.store.files.Stat(work); !os.IsNotExist(err) {
			t.Errorf("the work folder is there again after the video was removed with its files: %v", err)
		}
	})
}

// A removal that fails leaves the video in the library, and its waveform
// is measured again the next time it is asked for. A video removed and
// added again is measured too.
func TestAVideoThatStaysIsMeasuredAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, source, _ := anEpisodeWithWork(t)
		started := measuringBy(s)
		release := make(chan struct{})
		defer close(release)
		s.jobs.add(source, "render", "Render", stubbornJob(release))
		waitForRunning(t, s, source)

		// The job does not stop within the fifteen seconds the removal
		// gives it, which pass on the bubble's clock in no time.
		if err := s.RemoveEpisode(source, true); err == nil {
			t.Fatal("the video was removed while a job was still running on it")
		}
		if _, err := s.loudness(source); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if n := started.Load(); n != 1 {
			t.Errorf("the waveform of a video whose removal failed was measured %d times, not once", n)
		}

		// Removed for good, so it is measured no more, then added again.
		s.levels.closeEpisode(source)
		s.levels.start(source)
		synctest.Wait()
		if n := started.Load(); n != 1 {
			t.Errorf("a removed video was measured again, %d times in all", n)
		}
		s.levels.openEpisode(source)
		s.levels.start(source)
		synctest.Wait()
		if n := started.Load(); n != 2 {
			t.Errorf("a video added again after its removal was measured %d times in all, not twice", n)
		}
		s.levels.shutDown()
	})
}

// The window asks for a video's state while the video is removed with its
// files. The state asked before is still being read as the folder goes,
// and it places the window and keeps it: the folder of the video removed
// was there again, with chosen.json in it and nothing else. The reading
// is held in the probe of the video, where a slow drive holds it, so the
// removal ends in the middle of it.
func TestAStateStillReadAsAVideoIsRemovedMakesNoFolder(t *testing.T) {
	s, source, work := anEpisodeWithWork(t)
	reading, letGo := make(chan struct{}), make(chan struct{})
	var once sync.Once
	s.probeVideo = func(context.Context, string) (engine.SourceInfo, error) {
		once.Do(func() { close(reading) })
		<-letGo
		return engine.SourceInfo{Duration: 600, Width: 1920, Height: 1080, FPSNum: 25, FPSDen: 1}, nil
	}
	read := make(chan error)
	go func() {
		_, err := s.State(context.Background(), source)
		read <- err
	}()
	<-reading
	if err := s.RemoveEpisode(source, true); err != nil {
		t.Fatalf("removing the video: %v", err)
	}
	close(letGo)
	<-read
	if there, _ := afero.Exists(s.store.files, work); there {
		left, _ := afero.Glob(s.store.files, filepath.Join(work, "*"))
		t.Errorf("the removed video's folder is there again, with %v", left)
	}
}
