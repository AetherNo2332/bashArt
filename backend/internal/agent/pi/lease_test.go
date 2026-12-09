package pi

import "testing"

func TestParseLeaseOwner(t *testing.T) {
	cases := []struct {
		owner    string
		worker   string
		epoch    int64
		hasEpoch bool
		invalid  bool
	}{
		{owner: "worker", worker: "worker"},
		{owner: " worker ", worker: " worker "},
		{owner: " worker @ 2 ", worker: "worker", epoch: 2, hasEpoch: true},
		{owner: "worker@host@3", worker: "worker@host", epoch: 3, hasEpoch: true},
		{owner: "worker@9223372036854775807", worker: "worker", epoch: 9223372036854775807, hasEpoch: true},
		{owner: "", invalid: true},
		{owner: " \t", invalid: true},
		{owner: "@1", hasEpoch: true, invalid: true},
		{owner: "worker@", hasEpoch: true, invalid: true},
		{owner: "worker@0", hasEpoch: true, invalid: true},
		{owner: "worker@-1", hasEpoch: true, invalid: true},
		{owner: "worker@bad", hasEpoch: true, invalid: true},
		{owner: "worker@9223372036854775808", hasEpoch: true, invalid: true},
	}
	for _, tc := range cases {
		t.Run(tc.owner, func(t *testing.T) {
			worker, epoch, hasEpoch, err := ParseLeaseOwner(tc.owner)
			if worker != tc.worker || epoch != tc.epoch || hasEpoch != tc.hasEpoch || (err != nil) != tc.invalid {
				t.Fatalf("ParseLeaseOwner(%q) = %q, %d, %v, %v", tc.owner, worker, epoch, hasEpoch, err)
			}
		})
	}
}
