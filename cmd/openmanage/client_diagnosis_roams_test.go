package main

import (
	"reflect"
	"testing"
	"time"
)

func TestDiagRoams(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	since := t0
	cases := []struct {
		name   string
		events []diagEvent
		want   []advisorRoam
	}{
		{
			name:   "empty events give an empty non-nil slice",
			events: nil,
			want:   []advisorRoam{},
		},
		{
			name:   "event before since is dropped",
			events: []diagEvent{{Kind: "roam", From: "Kitchen AP", To: "Hallway AP", At: t0.Add(-time.Minute)}},
			want:   []advisorRoam{},
		},
		{
			name:   "event exactly at since is kept",
			events: []diagEvent{{Kind: "roam", From: "Kitchen AP", To: "Hallway AP", At: t0}},
			want:   []advisorRoam{{From: "Kitchen AP", To: "Hallway AP", At: t0}},
		},
		{
			name: "non-roam kinds are ignored",
			events: []diagEvent{
				{Kind: "connect", From: "Kitchen AP", To: "Hallway AP", At: t0.Add(time.Minute)},
				{Kind: "disconnect", From: "Kitchen AP", To: "Hallway AP", At: t0.Add(2 * time.Minute)},
			},
			want: []advisorRoam{},
		},
		{
			name:   "roam without a From is dropped",
			events: []diagEvent{{Kind: "roam", To: "Hallway AP", At: t0.Add(time.Minute)}},
			want:   []advisorRoam{},
		},
		{
			name:   "roam without a To is dropped",
			events: []diagEvent{{Kind: "roam", From: "Kitchen AP", At: t0.Add(time.Minute)}},
			want:   []advisorRoam{},
		},
		{
			name: "connect followed by a roam keeps only the roam",
			events: []diagEvent{
				{Kind: "connect", From: "Kitchen AP", To: "Kitchen AP", At: t0.Add(time.Minute)},
				{Kind: "roam", From: "Kitchen AP", To: "Hallway AP", At: t0.Add(5 * time.Minute)},
			},
			want: []advisorRoam{{From: "Kitchen AP", To: "Hallway AP", At: t0.Add(5 * time.Minute)}},
		},
		{
			name: "several roams keep their input order",
			events: []diagEvent{
				{Kind: "roam", From: "Kitchen AP", To: "Hallway AP", At: t0.Add(5 * time.Minute)},
				{Kind: "roam", From: "Hallway AP", To: "Attic AP", At: t0.Add(10 * time.Minute)},
			},
			want: []advisorRoam{
				{From: "Kitchen AP", To: "Hallway AP", At: t0.Add(5 * time.Minute)},
				{From: "Hallway AP", To: "Attic AP", At: t0.Add(10 * time.Minute)},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := diagRoams(c.events, since)
			if got == nil {
				t.Fatal("diagRoams returned nil, want an empty non-nil slice")
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("diagRoams = %+v, want %+v", got, c.want)
			}
		})
	}
}
