package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

func TestQualificationIDs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		records []firmwareHardwareQualification
		want    []int64
	}{
		{
			name:    "empty input gives an empty non-nil slice",
			records: nil,
			want:    []int64{},
		},
		{
			name:    "one record",
			records: []firmwareHardwareQualification{{ID: 7}},
			want:    []int64{7},
		},
		{
			name:    "ids come out sorted ascending",
			records: []firmwareHardwareQualification{{ID: 30}, {ID: 4}, {ID: 17}},
			want:    []int64{4, 17, 30},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := qualificationIDs(c.records)
			if got == nil {
				t.Fatal("qualificationIDs returned nil, want an empty non-nil slice")
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("qualificationIDs = %v, want %v", got, c.want)
			}
		})
	}
}

func TestD0name(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		decisions []autochannel.Decision
		want      string
	}{
		{
			name:      "empty list",
			decisions: nil,
			want:      "An access point",
		},
		{
			name:      "one decision",
			decisions: []autochannel.Decision{{Radio: autochannel.Radio{DeviceName: "Hallway AP"}}},
			want:      "Hallway AP",
		},
		{
			name: "several decisions use the first one",
			decisions: []autochannel.Decision{
				{Radio: autochannel.Radio{DeviceName: "Hallway AP"}},
				{Radio: autochannel.Radio{DeviceName: "Attic AP"}},
			},
			want: "Hallway AP",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := d0name(c.decisions); got != c.want {
				t.Fatalf("d0name = %q, want %q", got, c.want)
			}
		})
	}
}

func TestFloorImageGeometry(t *testing.T) {
	t.Parallel()
	crop := &floorCrop{X: 0.1, Y: 0.2, W: 0.5, H: 0.6}
	cases := []struct {
		name  string
		image floorImage
		want  floorImage
	}{
		{
			name:  "keeps position, width and crop and drops every picture fact",
			image: floorImage{X: 3.5, Y: 4.5, WidthM: 12, Crop: crop, PxW: 3000, PxH: 2000, Version: "v1"},
			want:  floorImage{X: 3.5, Y: 4.5, WidthM: 12, Crop: crop},
		},
		{
			name:  "no crop stays nil",
			image: floorImage{X: 0, Y: 0, WidthM: 5, PxW: 1000, PxH: 800, Version: "v2"},
			want:  floorImage{X: 0, Y: 0, WidthM: 5},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.image.geometry(); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("geometry = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestDigestServerTime(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   time.Time
		want string
	}{
		{
			name: "single digit day is not padded",
			in:   time.Date(2026, 11, 2, 9, 5, 0, 0, time.UTC),
			want: "Mon 2 Nov 09:05 UTC",
		},
		{
			name: "double digit day",
			in:   time.Date(2026, 11, 12, 9, 5, 0, 0, time.UTC),
			want: "Thu 12 Nov 09:05 UTC",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := digestServerTime(c.in); got != c.want {
				t.Fatalf("digestServerTime = %q, want %q", got, c.want)
			}
		})
	}
}
