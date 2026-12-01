package fakeengine

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
)

// UpdateRequest is one POST /containers/{id}/update the fake received: the
// container it addressed, the decoded body, and the raw bytes, so that a
// test can see which fields went over the wire.
type UpdateRequest struct {
	Ref  string
	Body container.UpdateConfig
	Raw  []byte
}

// UpdateRequests returns every update request received, refused ones
// included, in order.
func (s *Server) UpdateRequests() []UpdateRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]UpdateRequest(nil), s.updateReqs...)
}

// ContainerResources is what inspect reports of a container's resources
// and restart policy, for tests.
func (s *Server) ContainerResources(ref string) (container.Resources, container.RestartPolicy, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.findContainerLocked(ref)
	if c == nil {
		return container.Resources{}, container.RestartPolicy{}, false
	}
	return c.Resources, container.RestartPolicy{Name: container.RestartPolicyMode(c.RestartPolicy), MaximumRetryCount: c.RestartRetries}, true
}

// SetResources replaces a container's resources as another client's
// `docker update` would, emitting the update event. It checks nothing,
// unlike the HTTP route: it is how a test changes a value between two
// steps of the desk.
func (s *Server) SetResources(ref string, r container.Resources) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.findContainerLocked(ref)
	if c == nil {
		return false
	}
	c.Resources = r
	s.emit("container", "update", c.ID, s.containerAttrsLocked(c))
	return true
}

func (s *Server) containerAttrsLocked(c *Container) map[string]string {
	a := cloneMap(c.Labels)
	if a == nil {
		a = map[string]string{}
	}
	a["name"], a["image"] = c.Name, c.Image
	return a
}

// minMemory is the daemon's floor for a memory limit (linuxMinMemory).
const minMemory = 6 * 1024 * 1024

// cpusetSyntax is the daemon's cpuset grammar: numbers and ranges, comma
// separated.
var cpusetSyntax = regexp.MustCompile(`^[0-9]+(-[0-9]+)?(,[0-9]+(-[0-9]+)?)*$`)

// handleContainerUpdate is POST /containers/{id}/update with the daemon's
// own rules, in the daemon's order (moby: daemon/update.go, then
// verifyContainerResources with update set, then container.UpdateContainer
// in container/container_unix.go):
//
//   - the request's own values are validated first (400): the memory
//     floor, swap at least memory when both are sent, reservation at most
//     memory when both are sent, a CPU count and a quota or period in the
//     same request, the CPU range, the period range, the quota floor, the
//     cpuset, and the restart policy;
//   - the merge against the stored values then refuses (409, "Cannot
//     update container <id>: …"): a CPU count when a period or quota is
//     stored and the other way round, a memory value above the stored swap
//     when no swap is sent (whatever the stored swap, -1 included: the
//     daemon compares the numbers), and a restart policy other than "no"
//     on an auto-remove container;
//   - otherwise every field that is not zero (the process limit: not nil)
//     replaces the stored one, the restart policy when its name is set,
//     and the update event is emitted. A refused update changes nothing.
func (s *Server) handleContainerUpdate(w http.ResponseWriter, r *http.Request, ref string) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		httpError(w, http.StatusBadRequest, "reading the body: %v", err)
		return
	}
	var req container.UpdateConfig
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			httpError(w, http.StatusBadRequest, "invalid JSON: %v", err)
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.updateReqs = append(s.updateReqs, UpdateRequest{Ref: ref, Body: req, Raw: raw})
	c := s.findContainerLocked(ref)
	if c == nil {
		httpError(w, http.StatusNotFound, "No such container: %s", ref)
		return
	}
	if s.UpdateLog != nil {
		fmt.Fprintf(s.UpdateLog, "%s %s\n", c.Name, UpdateSummary(raw))
	}
	if msg := verifyUpdate(req); msg != "" {
		httpError(w, http.StatusBadRequest, "%s", msg)
		return
	}
	if msg := mergeConflict(c, req); msg != "" {
		httpError(w, http.StatusConflict, "Cannot update container %s: %s", c.ID, msg)
		return
	}
	in, cur := req.Resources, &c.Resources
	if in.CPUShares != 0 {
		cur.CPUShares = in.CPUShares
	}
	if in.NanoCPUs != 0 {
		cur.NanoCPUs = in.NanoCPUs
	}
	if in.CPUPeriod != 0 {
		cur.CPUPeriod = in.CPUPeriod
	}
	if in.CPUQuota != 0 {
		cur.CPUQuota = in.CPUQuota
	}
	if in.CpusetCpus != "" {
		cur.CpusetCpus = in.CpusetCpus
	}
	if in.Memory != 0 {
		cur.Memory = in.Memory
	}
	if in.MemorySwap != 0 {
		cur.MemorySwap = in.MemorySwap
	}
	if in.MemoryReservation != 0 {
		cur.MemoryReservation = in.MemoryReservation
	}
	if in.PidsLimit != nil {
		v := *in.PidsLimit
		if v <= 0 {
			v = 0 // the daemon stores "no limit" as 0
		}
		cur.PidsLimit = &v
	}
	if req.RestartPolicy.Name != "" {
		c.RestartPolicy = string(req.RestartPolicy.Name)
		c.RestartRetries = req.RestartPolicy.MaximumRetryCount
	}
	s.emit("container", "update", c.ID, s.containerAttrsLocked(c))
	writeJSON(w, http.StatusOK, container.UpdateResponse{})
}

// verifyUpdate is the daemon's check of the request's own values (400).
func verifyUpdate(req container.UpdateConfig) string {
	in := req.Resources
	switch {
	case in.Memory != 0 && in.Memory < minMemory:
		return "Minimum memory limit allowed is 6MB"
	case in.Memory > 0 && in.MemorySwap > 0 && in.MemorySwap < in.Memory:
		return "Minimum memoryswap limit should be larger than memory limit, see usage"
	case in.Memory > 0 && in.MemoryReservation > 0 && in.MemoryReservation > in.Memory:
		return "Minimum memory limit can not be less than memory reservation limit, see usage"
	case in.NanoCPUs > 0 && in.CPUPeriod > 0:
		return "Conflicting options: Nano CPUs and CPU Period cannot both be set"
	case in.NanoCPUs > 0 && in.CPUQuota > 0:
		return "Conflicting options: Nano CPUs and CPU Quota cannot both be set"
	case in.NanoCPUs < 0 || in.NanoCPUs > int64(fakeCPUs)*1e9:
		return fmt.Sprintf("range of CPUs is from 0.01 to %d.00, as there are only %d CPUs available", fakeCPUs, fakeCPUs)
	case in.CPUPeriod != 0 && (in.CPUPeriod < 1000 || in.CPUPeriod > 1000000):
		return "CPU cfs period can not be less than 1ms (i.e. 1000) or larger than 1s (i.e. 1000000)"
	case in.CPUQuota > 0 && in.CPUQuota < 1000:
		return "CPU cfs quota can not be less than 1ms (i.e. 1000)"
	}
	if in.CpusetCpus != "" {
		if !cpusetSyntax.MatchString(in.CpusetCpus) {
			return fmt.Sprintf("Invalid value %s for cpuset cpus: invalid format: %s", in.CpusetCpus, in.CpusetCpus)
		}
		for _, part := range strings.Split(in.CpusetCpus, ",") {
			lo, hi, _ := strings.Cut(part, "-")
			if hi == "" {
				hi = lo
			}
			a, _ := strconv.Atoi(lo)
			b, _ := strconv.Atoi(hi)
			if a > b || b >= fakeCPUs {
				return fmt.Sprintf("Requested CPUs are not available - requested %s, available: 0-%d", in.CpusetCpus, fakeCPUs-1)
			}
		}
	}
	p := req.RestartPolicy
	switch p.Name {
	case "", "no", "always", "unless-stopped", "on-failure":
	default:
		return fmt.Sprintf("invalid restart policy: unknown policy '%s'; use one of 'no', 'always', 'on-failure', or 'unless-stopped'", p.Name)
	}
	if p.MaximumRetryCount < 0 {
		return "invalid restart policy: maximum retry count cannot be negative"
	}
	if p.Name != "on-failure" && p.MaximumRetryCount != 0 {
		return "invalid restart policy: maximum retry count can only be used with 'on-failure'"
	}
	return ""
}

// mergeConflict is the daemon's merge refusal against what is stored (409).
func mergeConflict(c *Container, req container.UpdateConfig) string {
	in, cur := req.Resources, c.Resources
	switch {
	case in.NanoCPUs > 0 && cur.CPUPeriod > 0:
		return "Conflicting options: Nano CPUs cannot be updated as CPU Period has already been set"
	case in.NanoCPUs > 0 && cur.CPUQuota > 0:
		return "Conflicting options: Nano CPUs cannot be updated as CPU Quota has already been set"
	case in.CPUPeriod > 0 && cur.NanoCPUs > 0:
		return "Conflicting options: CPU Period cannot be updated as NanoCPUs has already been set"
	case in.CPUQuota > 0 && cur.NanoCPUs > 0:
		return "Conflicting options: CPU Quota cannot be updated as NanoCPUs has already been set"
	case in.Memory != 0 && in.Memory > cur.MemorySwap && in.MemorySwap == 0:
		return "Memory limit should be smaller than already set memoryswap limit, update the memoryswap at the same time"
	case req.RestartPolicy.Name != "" && req.RestartPolicy.Name != "no" && c.AutoRemove:
		return "Restart policy cannot be updated because AutoRemove is enabled for the container"
	}
	return ""
}

// SetLabel sets one label of a container, as no API request can: it is how
// a test changes a setting the edit form does not show. It emits nothing.
func (s *Server) SetLabel(ref, key, value string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.findContainerLocked(ref)
	if c == nil {
		return false
	}
	if c.Labels == nil {
		c.Labels = map[string]string{}
	}
	c.Labels[key] = value
	return true
}

// UpdateSummary is an update request as one line: every top-level field
// the body sets to something other than its zero value, with that value as
// compact JSON, in key order (RestartPolicy as Name:MaximumRetryCount when
// its name is set). Two clients that send the same update produce the same
// line, whatever zero fields each one also writes.
func UpdateSummary(raw []byte) string {
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil {
		return "invalid"
	}
	keys := make([]string, 0, len(body))
	for k := range body {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		v := body[k]
		if k == "RestartPolicy" {
			var p container.RestartPolicy
			if json.Unmarshal(v, &p) == nil && p.Name != "" {
				out = append(out, fmt.Sprintf("RestartPolicy=%s:%d", p.Name, p.MaximumRetryCount))
			}
			continue
		}
		var x any
		if json.Unmarshal(v, &x) != nil || zeroValue(x) {
			continue
		}
		compact, _ := json.Marshal(x)
		out = append(out, k+"="+string(compact))
	}
	if len(out) == 0 {
		return "(nothing)"
	}
	return strings.Join(out, " ")
}

func zeroValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case float64:
		return x == 0
	case string:
		return x == ""
	case bool:
		return !x
	case []any:
		return len(x) == 0
	case map[string]any:
		for _, e := range x {
			if !zeroValue(e) {
				return false
			}
		}
		return true
	}
	return false
}
