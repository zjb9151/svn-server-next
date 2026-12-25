package core

import (
	"testing"
	"time"
)

func TestParseBackupCronFiveAndSevenFields(t *testing.T) {
	if _, err := parseBackupCron("0 2 * * *"); err != nil {
		t.Fatalf("5-field: %v", err)
	}
	if _, err := parseBackupCron("0 0 2 * * ? *"); err != nil {
		t.Fatalf("7-field: %v", err)
	}
	if _, err := parseBackupCron("not a cron"); err == nil {
		t.Fatal("invalid spec must fail")
	}
	if _, err := parseBackupCron("@daily"); err != nil {
		t.Fatalf("@daily: %v", err)
	}
}

func TestNextRunsFiveTimes(t *testing.T) {
	times, err := NextRuns("0 2 * * *", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(times) != 5 {
		t.Fatalf("got %d times, want 5", len(times))
	}
	for i := 1; i < len(times); i++ {
		if !times[i].After(times[i-1]) {
			t.Fatalf("times not increasing: %v", times)
		}
	}
}

func TestLastDayAndYearCron(t *testing.T) {
	sched, err := parseBackupCron("0 0 2 L * ? *")
	if err != nil {
		t.Fatal(err)
	}
	next := sched.Next(time.Date(2026, 1, 30, 12, 0, 0, 0, time.Local))
	if next.Day() != 31 || next.Month() != 1 {
		t.Fatalf("last day = %v", next)
	}

	yearSched, err := parseBackupCron("0 0 2 1 1 ? 2028")
	if err != nil {
		t.Fatal(err)
	}
	n := yearSched.Next(time.Date(2026, 6, 1, 0, 0, 0, 0, time.Local))
	if n.Year() != 2028 || n.Month() != 1 || n.Day() != 1 {
		t.Fatalf("year schedule = %v", n)
	}
}
