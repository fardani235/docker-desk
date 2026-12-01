package fakeengine

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

const mib = 1 << 20

func ptr64(v int64) *int64 { return &v }

// TestContainerUpdateRules is the daemon's merge, rule by rule, with the
// status and the words a real daemon answered on Docker 29.10 (see
// docs/DECISIONS.md, round thirty-four). Every refused update must leave
// the stored values exactly as they were.
func TestContainerUpdateRules(t *testing.T) {
	limited := container.Resources{Memory: 64 * mib} // swap defaults to 128 MiB
	cases := []struct {
		name       string
		seed       ContainerSpec
		body       string
		code       int
		msg        string
		check      func(t *testing.T, r container.Resources, p container.RestartPolicy)
		wantEvents int
	}{
		{name: "zero means leave", seed: ContainerSpec{Resources: container.Resources{Memory: 64 * mib, CPUShares: 512, CpusetCpus: "0-1"}},
			body: `{"CpuShares":0,"Memory":0,"CpusetCpus":"","PidsLimit":null,"RestartPolicy":{"Name":""}}`, code: 200,
			check: func(t *testing.T, r container.Resources, p container.RestartPolicy) {
				if r.Memory != 64*mib || r.MemorySwap != 128*mib || r.CPUShares != 512 || r.CpusetCpus != "0-1" || r.PidsLimit != nil || p.Name != "no" {
					t.Errorf("a zero request changed a value: %+v %+v", r, p)
				}
			}, wantEvents: 1},
		{name: "memory below swap alone", seed: ContainerSpec{Resources: limited}, body: `{"Memory":104857600}`, code: 200,
			check: func(t *testing.T, r container.Resources, _ container.RestartPolicy) {
				if r.Memory != 100*mib || r.MemorySwap != 128*mib {
					t.Errorf("got %+v", r)
				}
			}, wantEvents: 1},
		{name: "memory above swap alone", seed: ContainerSpec{Resources: limited}, body: `{"Memory":209715200}`, code: 409,
			msg: "Memory limit should be smaller than already set memoryswap limit, update the memoryswap at the same time"},
		{name: "memory above unlimited swap alone", seed: ContainerSpec{Resources: container.Resources{Memory: 64 * mib, MemorySwap: -1}}, body: `{"Memory":209715200}`, code: 409,
			msg: "update the memoryswap at the same time"},
		{name: "memory on an unlimited container alone", body: `{"Memory":67108864}`, code: 409, msg: "already set memoryswap"},
		{name: "memory with unlimited swap", seed: ContainerSpec{Resources: container.Resources{Memory: 64 * mib, MemorySwap: -1}}, body: `{"Memory":8589934592,"MemorySwap":-1}`, code: 200,
			check: func(t *testing.T, r container.Resources, _ container.RestartPolicy) {
				if r.Memory != 8192*mib || r.MemorySwap != -1 {
					t.Errorf("got %+v", r)
				}
			}, wantEvents: 1},
		{name: "memory with swap", seed: ContainerSpec{Resources: limited}, body: `{"Memory":2147483648,"MemorySwap":4294967296}`, code: 200,
			check: func(t *testing.T, r container.Resources, _ container.RestartPolicy) {
				if r.Memory != 2048*mib || r.MemorySwap != 4096*mib {
					t.Errorf("got %+v", r)
				}
			}, wantEvents: 1},
		{name: "swap below memory in the request", seed: ContainerSpec{Resources: limited}, body: `{"Memory":104857600,"MemorySwap":52428800}`, code: 400,
			msg: "Minimum memoryswap limit should be larger than memory limit, see usage"},
		{name: "memory under the floor", seed: ContainerSpec{Resources: limited}, body: `{"Memory":1000}`, code: 400, msg: "Minimum memory limit allowed is 6MB"},
		{name: "reservation above memory in the request", seed: ContainerSpec{Resources: limited}, body: `{"Memory":104857600,"MemorySwap":209715200,"MemoryReservation":209715200}`, code: 400,
			msg: "Minimum memory limit can not be less than memory reservation limit"},
		{name: "count on a quota container", seed: ContainerSpec{Resources: container.Resources{CPUQuota: 50000, CPUPeriod: 100000}}, body: `{"NanoCpus":1000000000}`, code: 409,
			msg: "Nano CPUs cannot be updated as CPU Period has already been set"},
		{name: "count on a quota-only container", seed: ContainerSpec{Resources: container.Resources{CPUQuota: 50000}}, body: `{"NanoCpus":1000000000}`, code: 409,
			msg: "Nano CPUs cannot be updated as CPU Quota has already been set"},
		{name: "quota on a count container", seed: ContainerSpec{Resources: container.Resources{NanoCPUs: 15e8}}, body: `{"CpuQuota":50000}`, code: 409,
			msg: "CPU Quota cannot be updated as NanoCPUs has already been set"},
		{name: "period on a count container", seed: ContainerSpec{Resources: container.Resources{NanoCPUs: 15e8}}, body: `{"CpuPeriod":50000}`, code: 409,
			msg: "CPU Period cannot be updated as NanoCPUs has already been set"},
		{name: "count and quota together", body: `{"NanoCpus":1000000000,"CpuQuota":50000}`, code: 400, msg: "Nano CPUs and CPU Quota cannot both be set"},
		{name: "count on a count container", seed: ContainerSpec{Resources: container.Resources{NanoCPUs: 15e8}}, body: `{"NanoCpus":2000000000}`, code: 200,
			check: func(t *testing.T, r container.Resources, _ container.RestartPolicy) {
				if r.NanoCPUs != 2e9 || r.CPUQuota != 0 || r.CPUPeriod != 0 {
					t.Errorf("got %+v", r)
				}
			}, wantEvents: 1},
		{name: "too many CPUs", body: `{"NanoCpus":99000000000}`, code: 400, msg: "range of CPUs is from 0.01 to 4.00"},
		{name: "period out of range", body: `{"CpuPeriod":500}`, code: 400, msg: "CPU cfs period can not be less than 1ms"},
		{name: "cpuset syntax", body: `{"CpusetCpus":"abc"}`, code: 400, msg: "Invalid value abc for cpuset cpus"},
		{name: "cpuset beyond the host", body: `{"CpusetCpus":"0-99"}`, code: 400, msg: "Requested CPUs are not available"},
		{name: "process limit set", body: `{"PidsLimit":100}`, code: 200,
			check: func(t *testing.T, r container.Resources, _ container.RestartPolicy) {
				if r.PidsLimit == nil || *r.PidsLimit != 100 {
					t.Errorf("got %v", r.PidsLimit)
				}
			}, wantEvents: 1},
		{name: "process limit removed with -1", seed: ContainerSpec{Resources: container.Resources{PidsLimit: ptr64(100)}}, body: `{"PidsLimit":-1}`, code: 200,
			check: func(t *testing.T, r container.Resources, _ container.RestartPolicy) {
				if r.PidsLimit == nil || *r.PidsLimit != 0 {
					t.Errorf("want the daemon's stored 0, got %v", r.PidsLimit)
				}
			}, wantEvents: 1},
		{name: "restart policy", body: `{"RestartPolicy":{"Name":"on-failure","MaximumRetryCount":3}}`, code: 200,
			check: func(t *testing.T, _ container.Resources, p container.RestartPolicy) {
				if p.Name != "on-failure" || p.MaximumRetryCount != 3 {
					t.Errorf("got %+v", p)
				}
			}, wantEvents: 1},
		{name: "unknown restart policy", body: `{"RestartPolicy":{"Name":"bogus"}}`, code: 400, msg: "unknown policy 'bogus'"},
		{name: "retries without on-failure", body: `{"RestartPolicy":{"Name":"always","MaximumRetryCount":3}}`, code: 400, msg: "maximum retry count can only be used with 'on-failure'"},
		{name: "restart policy on auto-remove", seed: ContainerSpec{AutoRemove: true}, body: `{"RestartPolicy":{"Name":"always"}}`, code: 409,
			msg: "Restart policy cannot be updated because AutoRemove is enabled for the container"},
		{name: "no on auto-remove", seed: ContainerSpec{AutoRemove: true}, body: `{"RestartPolicy":{"Name":"no"}}`, code: 200, wantEvents: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			spec := tc.seed
			spec.Name, spec.Image = "box", "app:1"
			id := s.AddContainer(spec)
			beforeR, beforeP, _ := s.ContainerResources(id)
			before := len(s.evHistory)
			rec := post(s, "/containers/"+id+"/update", tc.body)
			if rec.Code != tc.code {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.code, rec.Body)
			}
			if tc.msg != "" && !strings.Contains(rec.Body.String(), tc.msg) {
				t.Errorf("message %s, want %q", rec.Body, tc.msg)
			}
			if tc.code == 409 && !strings.Contains(rec.Body.String(), "Cannot update container "+id+": ") {
				t.Errorf("a merge refusal names the container as the daemon does: %s", rec.Body)
			}
			afterR, afterP, _ := s.ContainerResources(id)
			if tc.code != 200 {
				if !reflect.DeepEqual(beforeR, afterR) || beforeP != afterP {
					t.Errorf("a refused update changed the container: %+v %+v -> %+v %+v", beforeR, beforeP, afterR, afterP)
				}
			}
			if tc.check != nil {
				tc.check(t, afterR, afterP)
			}
			events := s.evHistory[before:]
			if len(events) != tc.wantEvents {
				t.Fatalf("%d events, want %d: %v", len(events), tc.wantEvents, events)
			}
			if tc.wantEvents == 1 && (events[0].Action != "update" || events[0].Actor.ID != id || events[0].Actor.Attributes["name"] != "box") {
				t.Errorf("event %+v", events[0])
			}
			if reqs := s.UpdateRequests(); len(reqs) != 1 || reqs[0].Ref != id {
				t.Errorf("recorded %+v", reqs)
			}
		})
	}
}

func TestContainerUpdateUnknownContainer(t *testing.T) {
	s := New()
	rec := post(s, "/containers/gone/update", `{"Memory":104857600}`)
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "No such container: gone") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// TestCreateStoresTheDaemonsSwapDefault: a memory limit without swap is
// inspected with twice the memory as its swap total, and auto-remove is
// stored, refused with a restart policy as the daemon refuses it.
func TestCreateStoresTheDaemonsSwapDefault(t *testing.T) {
	s := New()
	s.AddImage(7_000_000, time.Hour, "alpine:3.20")
	if rec := post(s, "/containers/create?name=mem", `{"Image":"alpine:3.20","HostConfig":{"Memory":67108864,"AutoRemove":true}}`); rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	c := s.containers[s.ContainerID("mem")]
	if c.Resources.MemorySwap != 128*mib || !c.AutoRemove {
		t.Errorf("stored %+v auto-remove %v", c.Resources, c.AutoRemove)
	}
	if rec := post(s, "/containers/create?name=rst", `{"Image":"alpine:3.20","HostConfig":{"AutoRemove":true,"RestartPolicy":{"Name":"always"}}}`); rec.Code != 400 {
		t.Errorf("auto-remove with a restart policy: %d %s", rec.Code, rec.Body)
	}
}
