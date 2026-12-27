package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSetTimes(t *testing.T) {
	d := newDesk(t, crewOfThree)
	d.must(d.s.scripts.Save("look", scriptHead+"- back\n"))
	d.ask("/api/times", Schedule{Script: "look", Only: []string{"bosses"}, At: "07:30", Days: []int{1, 2, 3, 4, 5}, StopAll: true, On: true})
	for _, wrong := range []Schedule{{Script: "look", At: "7:30"}, {Script: "gone", At: "07:30"}, {Script: "look", At: "07:30", Only: []string{"nobody"}}, {Routine: "gone", At: "07:30"}, {Script: "look", At: "07:30", Days: []int{7}}} {
		if code, _ := d.call("POST", "/api/times", wrong, nil); code == http.StatusOK {
			t.Errorf("%+v was accepted", wrong)
		}
	}
	at := func(clock string) time.Time {
		when, err := time.ParseInLocation("2006-01-02 15:04", clock, time.Local)
		d.must(err)
		return when
	}
	ran := func() int { return len(d.s.runs.list()) }
	settled := func() {
		d.s.mu.Lock()
		jobs := append([]*job(nil), d.s.jobs...)
		d.s.mu.Unlock()
		for _, j := range jobs {
			<-j.done
		}
	}

	// 2027-03-01 is a Monday.
	d.s.tick(at("2027-02-28 07:30")) // Sunday
	d.s.tick(at("2027-03-01 07:29"))
	if ran() != 0 || len(d.s.jobs) != 0 {
		t.Fatal("ran at the wrong time")
	}
	d.s.tick(at("2027-03-01 07:30"))
	d.s.tick(at("2027-03-01 07:31"))
	settled()
	if ran() != 1 {
		t.Fatalf("%d runs", ran())
	}
	if run := d.latest(); run.By != "clock" || run.Result != passed || len(run.Phones) != 1 {
		t.Errorf("%+v", run)
	}
	d.s.refresh()
	if s := d.s.state(); s.Phones[2].State != Off || s.Latest.Name != "look" {
		t.Errorf("the phone it switched on is %s, latest %+v", s.Phones[2].State, s.Latest)
	}

	// While its phone is busy it waits, and after an hour it lets go, with a note.
	stuck := make(chan struct{})
	d.s.mu.Lock()
	d.s.begin(&job{Name: "Something long", phones: d.s.c.phones, work: until(stuck)})
	d.s.mu.Unlock()
	d.s.tick(at("2027-03-02 07:30"))
	d.s.tick(at("2027-03-02 08:29"))
	if d.s.times.all()[0].LastDay != "2027-03-01" {
		t.Error("gave up too early")
	}
	d.s.tick(at("2027-03-02 08:31"))
	if one := d.s.times.all()[0]; one.LastDay != "2027-03-02" || !strings.Contains(one.LastNote, "Missed at 07:30") {
		t.Errorf("%+v", one)
	}
	close(stuck)
	settled()
	if ran() != 1 {
		t.Error("ran although it was too late")
	}

	// It is still there after a restart, and gone when deleted. A broken file is
	// never written over.
	again := newSchedules(d.s.times.file)
	if len(again.all()) != 1 {
		t.Error("the set time is gone after a restart")
	}
	d.call("DELETE", "/api/times/"+again.list[0].ID, nil, nil)
	if len(d.s.times.all()) != 0 {
		t.Error("it can't be deleted")
	}
	d.must(os.WriteFile(d.s.times.file, []byte("[{"), 0o600))
	if s := newSchedules(d.s.times.file); s.err == nil || s.delete("x") == nil {
		t.Error("a broken file is written over")
	}
}

func TestBadConnections(t *testing.T) {
	d := newDesk(t, crewOfThree)
	guard, boss := d.s.c.phones[0], d.s.c.phones[2]
	get := func(p *Phone) (time.Duration, error) {
		began := time.Now()
		resp, err := http.Post(p.BackendURL()+"/x", "text/plain", strings.NewReader(strings.Repeat("a", 10<<10)))
		if err == nil {
			_, err = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		return time.Since(began), err
	}
	d.ask("/api/network", map[string]any{"only": []string{"guards"}, "state": "offline"})
	if _, err := get(guard); err == nil {
		t.Error("offline, and the backend answered")
	}
	if _, err := get(boss); err != nil {
		t.Errorf("the others are cut off too: %v", err)
	}
	if s := d.s.state(); s.Phones[0].Network != netOffline || s.Phones[2].Network != netNormal {
		t.Errorf("%+v", s.Phones)
	}
	d.ask("/api/network", map[string]any{"only": []string{"guards"}, "state": "slow"})
	if took, err := get(guard); err != nil || took < slowDelay {
		t.Errorf("slow took %s: %v", took, err)
	}
	d.ask("/api/network", map[string]any{"state": "normal"})
	if took, err := get(guard); err != nil || took > slowDelay/2 {
		t.Errorf("normal took %s: %v", took, err)
	}
}

func until(done chan struct{}) func(context.Context, *Fleet) error {
	return func(context.Context, *Fleet) error { <-done; return nil }
}
