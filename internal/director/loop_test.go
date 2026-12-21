package director

import "testing"

func TestQueueTimedOut(t *testing.T) {
	const queuedAt = int64(1000)
	cases := []struct {
		name    string
		now     int64
		botFill bool
		want    bool
	}{
		{"before limit", queuedAt + 59, false, false},
		{"at limit", queuedAt + 60, false, false},
		{"past limit", queuedAt + 61, false, true},
		{"bot fill past max wait", queuedAt + 61, true, false},
		{"bot fill at extended limit", queuedAt + 90, true, false},
		{"bot fill past extended limit", queuedAt + 91, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := QueueTimedOut(c.now, queuedAt, 60, c.botFill); got != c.want {
				t.Fatalf("QueueTimedOut = %v, want %v", got, c.want)
			}
		})
	}
}

func TestNoServerExpired(t *testing.T) {
	since := int64(1000)
	cases := []struct {
		name  string
		now   int64
		since *int64
		want  bool
	}{
		{"not marked", 2000, nil, false},
		{"within grace", since + 14, &since, false},
		{"at grace", since + 15, &since, true},
		{"past grace", since + 16, &since, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NoServerExpired(c.now, c.since, 15); got != c.want {
				t.Fatalf("NoServerExpired = %v, want %v", got, c.want)
			}
		})
	}
}
