package main

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

func (r *runner) client(i int, role role, release <-chan struct{}) {
	sess, err := r.openSession(i, r.termSizeFor(role))
	if err != nil {
		r.results.fail(err)
		return
	}
	defer sess.close()
	sessionStart := time.Now()

	stdout, stdin, stderr, err := startShell(sess)
	if err != nil {
		r.results.fail(err)
		return
	}
	r.results.countLive()
	defer r.results.live.Add(-1)

	stop := make(chan struct{})
	var actors sync.WaitGroup
	defer actors.Wait()
	defer close(stop)
	journey, sink := r.startActor(&actors, role, stdin, stop)

	drained := make(chan drainResult, 1)
	go drain(stdout, sessionStart, sink, drained)

	res, err := holdUntilReleased(sess, stderr, drained, release)
	if err != nil {
		r.results.fail(err)
		return
	}
	r.results.recordSession(journey, sess.connect, res, time.Since(sessionStart))
}

func (r *runner) termSizeFor(role role) termSize {
	if role.plays() {
		return playerTermSize
	}
	return r.cfg.menuSize
}

func holdUntilReleased(
	sess *session, stderr *syncBuffer, drained <-chan drainResult, release <-chan struct{},
) (drainResult, error) {
	select {
	case <-drained:
		// stdout's EOF can precede the ssh package copying stderr: read too soon, a refusal reads as a silent hang-up.
		waitExit(sess)
		return drainResult{}, endedError(stderr.String())
	case <-release:
	}
	_ = sess.Close()
	res := <-drained
	if res.err != nil && !errors.Is(res.err, io.EOF) {
		return res, fmt.Errorf("read: %w", res.err)
	}
	return res, nil
}

func (r *runner) startActor(wg *sync.WaitGroup, role role, stdin io.WriteCloser, stop <-chan struct{}) (string, io.Writer) {
	switch {
	case role.plays():
		scr := newScreen(termWidth, termHeight)
		b := &bot{host: role.host, seats: role.seats, table: role.table, scr: scr, keys: stdin, pace: role.pace, stats: r.results, stop: stop}
		wg.Go(b.run)
		return "play", scr
	case r.cfg.journey == "menu":
		wg.Go(func() { parkInJoinBrowser(stdin, stop) })
	}
	return r.cfg.journey, io.Discard
}

type drainResult struct {
	bytes      int64
	reads      int
	firstFrame time.Duration
	err        error
}

func drain(out io.Reader, since time.Time, sink io.Writer, done chan<- drainResult) {
	buf := make([]byte, 32*1024)
	var res drainResult
	for {
		n, err := out.Read(buf)
		if n > 0 {
			if res.firstFrame == 0 {
				res.firstFrame = time.Since(since)
			}
			res.bytes += int64(n)
			res.reads++
			_, _ = sink.Write(buf[:n])
		}
		if err != nil {
			res.err = err
			done <- res
			return
		}
	}
}

const idleReaperDodgeInterval = 60 * time.Second

func parkInJoinBrowser(in io.WriteCloser, stop <-chan struct{}) {
	defer func() { _ = in.Close() }()
	if !typeAfter(in, stop, 2*time.Second, keyJoinBrowser) || !typeAfter(in, stop, 1500*time.Millisecond, keyDown) {
		return
	}
	for keys := []string{keyUp, keyDown}; ; keys[0], keys[1] = keys[1], keys[0] {
		if !typeAfter(in, stop, idleReaperDodgeInterval, keys[0]) {
			return
		}
	}
}

func typeAfter(in io.Writer, stop <-chan struct{}, wait time.Duration, key string) (typed bool) {
	select {
	case <-stop:
		return false
	case <-time.After(wait):
	}
	_, err := io.WriteString(in, key)
	return err == nil
}
