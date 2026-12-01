package plan

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/fardani235/docker-desk/internal/engine"
)

// Editing a container's limits in place (openspec change
// edit-container-limits; docs/DECISIONS.md, round thirty-four): the form
// is pre-filled from the container's own inspect document, an empty field
// leaves a value, and the daemon's merge rules are checked here, before
// anything is sent, so that a request the daemon would refuse is not made.

// Limits are the values the edit form shows: a container's updatable
// resources and restart policy as its inspect document reports them. A
// zero means unset, as it does to the daemon.
type Limits struct {
	Memory            int64 // bytes
	MemorySwap        int64 // bytes, memory plus swap; -1 unlimited
	MemoryReservation int64 // bytes
	NanoCPUs          int64
	CPUShares         int64
	CPUQuota          int64
	CPUPeriod         int64
	CpusetCpus        string
	// PidsLimit 0 is no limit, however the daemon reports it (null, 0, -1).
	PidsLimit int64
	Restart   RestartSpec // Name is never "": the daemon's "" is "no"
	// AutoRemove is --rm: the daemon allows no restart policy with it. It
	// is not editable.
	AutoRemove bool
}

// QuotaMode reports whether the container's CPU is set by a quota or a
// period, which an update cannot clear and a CPU count cannot join.
func (l Limits) QuotaMode() bool { return l.CPUQuota > 0 || l.CPUPeriod > 0 }

// limitsDoc is the narrow part of the inspect document the edit reads.
type limitsDoc struct {
	HostConfig *rawHost `json:"HostConfig"`
}

// ReadLimits reads the edit form's values from the container's inspect
// document. Unlike a re-create's Clone it refuses nothing: an update
// reproduces nothing, it changes numbers the daemon already holds, so a
// privileged container with a fixed address is as editable as any other.
func ReadLimits(detail engine.ContainerDetail) (Limits, error) {
	var doc limitsDoc
	if err := decodeDoc("container", detail.Raw, &doc); err != nil {
		return Limits{}, err
	}
	h := doc.HostConfig
	if h == nil {
		return Limits{}, errors.New("the container's inspect document has no host configuration")
	}
	l := Limits{
		Memory: h.Memory, MemorySwap: h.MemorySwap, MemoryReservation: h.MemoryReservation,
		NanoCPUs: h.NanoCPUs, CPUShares: h.CPUShares, CPUQuota: h.CPUQuota, CPUPeriod: h.CPUPeriod,
		CpusetCpus: h.CpusetCpus,
		Restart:    RestartSpec{Name: h.RestartPolicy.Name, MaximumRetryCount: h.RestartPolicy.MaximumRetryCount},
		AutoRemove: h.AutoRemove,
	}
	if h.PidsLimit != nil && *h.PidsLimit > 0 {
		l.PidsLimit = *h.PidsLimit
	}
	if l.Restart.Name == "" {
		l.Restart.Name = "no"
	}
	if l.Restart.Name != "on-failure" {
		l.Restart.MaximumRetryCount = 0
	}
	return l, nil
}

// ---- the form's fields -----------------------------------------------------

// The edit form's fields, after the create form's, so that one FieldError
// type places an error in either form.
const (
	FieldMemory Field = iota + FieldCommand + 1
	FieldSwap
	FieldReservation
	FieldCPUs
	FieldCPUQuota
	FieldCPUPeriod
	FieldShares
	FieldCpuset
	FieldPids
	FieldUpdateRestart
)

// UpdateInput is the edit form's text, exactly as typed. Restart is the
// create form's notation: a policy, or on-failure:N.
type UpdateInput struct {
	Memory, Swap, Reservation string
	CPUs, CPUQuota, CPUPeriod string
	Shares, Cpuset, Pids      string
	Restart                   string
}

// Prefill is the form's text for the values the daemon reports. An unset
// value is an empty field, never "0"; memory is in the largest unit that
// is exact, so the text parses back to the same number.
func Prefill(l Limits) UpdateInput {
	in := UpdateInput{
		Memory: BytesInput(l.Memory), Reservation: BytesInput(l.MemoryReservation),
		CPUs: CPUsInput(l.NanoCPUs), Cpuset: l.CpusetCpus,
		Restart: l.Restart.Name,
	}
	switch {
	case l.MemorySwap == -1:
		in.Swap = "-1"
	default:
		in.Swap = BytesInput(l.MemorySwap)
	}
	if l.CPUQuota > 0 {
		in.CPUQuota = strconv.FormatInt(l.CPUQuota, 10)
	}
	if l.CPUPeriod > 0 {
		in.CPUPeriod = strconv.FormatInt(l.CPUPeriod, 10)
	}
	if l.CPUShares > 0 {
		in.Shares = strconv.FormatInt(l.CPUShares, 10)
	}
	if l.PidsLimit > 0 {
		in.Pids = strconv.FormatInt(l.PidsLimit, 10)
	}
	if l.Restart.Name == "on-failure" && l.Restart.MaximumRetryCount > 0 {
		in.Restart += ":" + strconv.Itoa(l.Restart.MaximumRetryCount)
	}
	return in
}

const (
	kib = int64(1) << 10
	mib = int64(1) << 20
	gib = int64(1) << 30
)

// BytesInput is a byte count as the form's text: g, m or k when exact,
// otherwise the bytes; "" for zero.
func BytesInput(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n%gib == 0:
		return strconv.FormatInt(n/gib, 10) + "g"
	case n%mib == 0:
		return strconv.FormatInt(n/mib, 10) + "m"
	case n%kib == 0:
		return strconv.FormatInt(n/kib, 10) + "k"
	}
	return strconv.FormatInt(n, 10)
}

// CPUsInput is a NanoCPUs value as a decimal CPU count, every digit the
// daemon holds kept; "" for zero.
func CPUsInput(nano int64) string {
	if nano <= 0 {
		return ""
	}
	s := strconv.FormatInt(nano/1e9, 10)
	if frac := nano % 1e9; frac != 0 {
		s += "." + strings.TrimRight(fmt.Sprintf("%09d", frac), "0")
	}
	return s
}

// ---- parsers ---------------------------------------------------------------

// MinNanoCPUs is the smallest CPU count, 0.01: the daemon turns a count
// into a quota over a 100 ms period, and the kernel refuses a quota under
// 1 ms (the daemon's own message gives the range as from 0.01).
const MinNanoCPUs = 1e7

// MinMemory is the daemon's smallest memory limit and reservation.
const MinMemory = 6 * mib

// maxBytes bounds a typed byte count far above any machine, and far below
// an overflow.
const maxBytes = int64(1) << 60

// maxShares is the kernel's largest CPU weight in shares.
const maxShares = 262144

var bytesSyntax = regexp.MustCompile(`^([0-9]+)(?:\.([0-9]+))?\s*([kmg])?(i?b)?$`)

// ParseBytes reads a byte count as `docker run --memory` does: digits, an
// optional fraction, and an optional b, k, m or g (k, m and g are binary;
// a trailing b or ib is allowed after them). "" is (0, false, nil): the
// field leaves the value.
func ParseBytes(s string) (int64, bool, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "" {
		return 0, false, nil
	}
	m := bytesSyntax.FindStringSubmatch(t)
	if m == nil || (m[3] == "" && m[4] != "" && m[4] != "b") {
		return 0, false, fmt.Errorf("%q is not a size: a number with an optional b, k, m or g, such as 512m or 1.5g", s)
	}
	mult := int64(1)
	switch m[3] {
	case "k":
		mult = kib
	case "m":
		mult = mib
	case "g":
		mult = gib
	}
	if len(m[1]) > 19 || len(m[2]) > 9 {
		return 0, false, fmt.Errorf("%s is too large or too precise for a size", text(strings.TrimSpace(s)))
	}
	whole, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || whole > maxBytes/mult {
		return 0, false, fmt.Errorf("%s is too large for a size", text(strings.TrimSpace(s)))
	}
	n := whole * mult
	if m[2] != "" {
		frac, _ := strconv.ParseInt(m[2], 10, 64)
		// The fraction's bytes, truncated as the CLI truncates them.
		n += frac * mult / int64(math.Pow10(len(m[2])))
	}
	if n > maxBytes {
		return 0, false, fmt.Errorf("%s is too large for a size", text(strings.TrimSpace(s)))
	}
	return n, true, nil
}

// ParseMemory reads a memory limit or reservation: a size of at least the
// daemon's 6 MiB. Zero is refused, because to the daemon it means "leave".
func ParseMemory(s string) (int64, bool, error) {
	n, set, err := ParseBytes(s)
	switch {
	case err != nil || !set:
		return 0, set, err
	case n == 0:
		return 0, false, errors.New("0 would leave the value as it is: an update cannot remove a memory limit")
	case n < MinMemory:
		return 0, false, fmt.Errorf("%s is below the daemon's minimum of 6 MiB", LimitBytes(n))
	}
	return n, true, nil
}

// ParseSwap reads memory plus swap: a size, or -1 for unlimited swap.
func ParseSwap(s string) (int64, bool, error) {
	if strings.TrimSpace(s) == "-1" {
		return -1, true, nil
	}
	n, set, err := ParseBytes(s)
	switch {
	case err != nil:
		return 0, false, fmt.Errorf("%w, or -1 for unlimited swap", err)
	case set && n == 0:
		return 0, false, errors.New("0 would leave the value as it is: use -1 for unlimited swap")
	}
	return n, set, err
}

// ParseCPUs reads a CPU count, with at most three decimals, as NanoCPUs.
func ParseCPUs(s string) (int64, bool, error) {
	t := strings.TrimSpace(s)
	if t == "" {
		return 0, false, nil
	}
	whole, frac, hasFrac := strings.Cut(t, ".")
	if whole == "" && hasFrac {
		whole = "0" // .5, as the CLI takes it
	}
	if whole == "" || !allDigits(whole) || (hasFrac && (frac == "" || !allDigits(frac))) {
		return 0, false, fmt.Errorf("%q is not a CPU count: a number such as 2 or 1.5", s)
	}
	if len(frac) > 3 {
		return 0, false, fmt.Errorf("%s: a CPU count has at most three decimals", text(t))
	}
	if len(whole) > 6 {
		return 0, false, fmt.Errorf("%s is too many CPUs", text(t))
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	n := w * 1e9
	if frac != "" {
		f, _ := strconv.ParseInt(frac+strings.Repeat("0", 9-len(frac)), 10, 64)
		n += f
	}
	if n == 0 {
		return 0, false, errors.New("0 would leave the value as it is: an update cannot remove a CPU limit")
	}
	if n < MinNanoCPUs {
		return 0, false, fmt.Errorf("%s is below 0.01 CPUs: the daemon makes it a quota under the kernel's 1 ms floor, and the container would not start", text(t))
	}
	return n, true, nil
}

// parseCount reads a whole number of at least min (and at most max when
// max > 0).
func parseCount(s, what string, min, max int64) (int64, bool, error) {
	t := strings.TrimSpace(s)
	if t == "" {
		return 0, false, nil
	}
	neg := strings.HasPrefix(t, "-")
	digits := strings.TrimPrefix(t, "-")
	if digits == "" || !allDigits(digits) || len(digits) > 18 {
		return 0, false, fmt.Errorf("%q is not a whole number (%s)", s, what)
	}
	n, _ := strconv.ParseInt(digits, 10, 64)
	if neg {
		n = -n
	}
	if n < min || (max > 0 && n > max) {
		if max > 0 {
			return 0, false, fmt.Errorf("%s must be from %d to %d, not %d", what, min, max, n)
		}
		return 0, false, fmt.Errorf("%s must be at least %d, not %d", what, min, n)
	}
	return n, true, nil
}

// ParseShares reads CPU shares, a relative weight.
func ParseShares(s string) (int64, bool, error) {
	if strings.TrimSpace(s) == "0" {
		return 0, false, errors.New("0 would leave the value as it is: an update cannot reset CPU shares")
	}
	return parseCount(s, "CPU shares", 1, maxShares)
}

// ParseCPUQuota reads a CFS quota in microseconds, at least the daemon's
// 1000.
func ParseCPUQuota(s string) (int64, bool, error) {
	return parseCount(s, "the CPU quota, in microseconds,", 1000, 0)
}

// ParseCPUPeriod reads a CFS period in microseconds, from the daemon's
// 1000 to 1000000.
func ParseCPUPeriod(s string) (int64, bool, error) {
	return parseCount(s, "the CPU period, in microseconds,", 1000, 1000000)
}

// ParsePids reads the process limit: a count, or 0 or -1 for none. The
// second result is false only for an empty field.
func ParsePids(s string) (int64, bool, error) {
	n, set, err := parseCount(s, "the process limit (0 or -1 for none)", -1, 0)
	if set && n < 0 {
		n = 0
	}
	return n, set, err
}

var cpusetSyntax = regexp.MustCompile(`^[0-9]{1,4}(-[0-9]{1,4})?(,[0-9]{1,4}(-[0-9]{1,4})?)*$`)

// ParseCpuset reads a cpuset: CPU numbers and ascending ranges, such as
// 0-3 or 0,2. Whether the CPUs exist is the daemon's to say.
func ParseCpuset(s string) (string, bool, error) {
	t := strings.TrimSpace(s)
	if t == "" {
		return "", false, nil
	}
	if !cpusetSyntax.MatchString(t) {
		return "", false, fmt.Errorf("%q is not a cpuset: CPU numbers and ranges, such as 0-3 or 0,2", s)
	}
	for _, part := range strings.Split(t, ",") {
		lo, hi, ok := strings.Cut(part, "-")
		if !ok {
			continue
		}
		a, _ := strconv.Atoi(lo)
		b, _ := strconv.Atoi(hi)
		if a > b {
			return "", false, fmt.Errorf("%s: a range goes from the lower CPU to the higher", text(part))
		}
	}
	return t, true, nil
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// ---- the form's rules ------------------------------------------------------

// UpdateSpec is a confirmed-to-be edit: the values the form showed, and
// exactly the request that will be sent. Changes are display text.
type UpdateSpec struct {
	// Shown is what the form displayed, read from the daemon. The plan and
	// the job refuse when the daemon's values differ from it.
	Shown Limits
	// Request is sent as it is: every unset field is "leave".
	Request engine.UpdateSpec
	// Changes are the values that change, old and new, in the form's order.
	Changes []LimitChange
	// SwapCarried is set when swap is in the request at the value it had,
	// because the daemon requires it beside a memory value above it.
	SwapCarried bool
}

// LimitChange is one value an edit changes, as text.
type LimitChange struct {
	Field Field
	Name  string
	Old   string
	New   string
}

// ParseUpdate reads the edit form against the values it showed and checks
// the daemon's rules on the result. A field whose text is the pre-filled
// text, or empty, leaves its value: only what the operator changed is
// sent, besides the one value the daemon requires with another (swap
// beside a memory value above the stored swap). hostCPUs, when known (> 0),
// bounds the CPU count as the daemon does.
func ParseUpdate(cur Limits, in UpdateInput, hostCPUs int) (UpdateSpec, error) {
	pre := Prefill(cur)
	// A field whose text is the pre-filled text is not read at all: it
	// may hold a value the daemon accepted from another client that this
	// form would not let anyone type (1.23456789 CPUs).
	untouched := func(typed, filled string) bool { return strings.TrimSpace(typed) == filled }
	u := UpdateSpec{Shown: cur}
	req := &u.Request

	var mem, swap, res int64
	var memSet, swapSet, resSet bool
	var err error
	if !untouched(in.Memory, pre.Memory) {
		if mem, memSet, err = ParseMemory(in.Memory); err != nil {
			return UpdateSpec{}, fieldErr(FieldMemory, -1, err)
		}
	}
	memSent := memSet && mem != cur.Memory
	if !untouched(in.Swap, pre.Swap) {
		if swap, swapSet, err = ParseSwap(in.Swap); err != nil {
			return UpdateSpec{}, fieldErr(FieldSwap, -1, err)
		}
	}
	swapSent := swapSet && swap != cur.MemorySwap
	if !untouched(in.Reservation, pre.Reservation) {
		if res, resSet, err = ParseMemory(in.Reservation); err != nil {
			return UpdateSpec{}, fieldErr(FieldReservation, -1, err)
		}
	}
	resSent := resSet && res != cur.MemoryReservation

	// The memory and swap pair, on the values the container would have.
	m, sw, r := cur.Memory, cur.MemorySwap, cur.MemoryReservation
	if memSent {
		m = mem
	}
	if swapSent {
		sw = swap
	}
	if resSent {
		r = res
	}
	if memSent || swapSent {
		switch {
		case m == 0:
			return UpdateSpec{}, fieldErr(FieldSwap, -1, errors.New("swap needs a memory limit: set memory too"))
		case sw > 0 && sw < m:
			at := FieldSwap
			if !swapSent {
				at = FieldMemory
			}
			return UpdateSpec{}, fieldErr(at, -1, fmt.Errorf("swap (memory plus swap, %s) must be at least memory (%s), or -1 for unlimited: raise swap with memory", LimitBytes(sw), LimitBytes(m)))
		case memSent && !swapSent && sw == 0:
			return UpdateSpec{}, fieldErr(FieldSwap, -1, errors.New("swap must be set with memory: memory plus swap, at least memory, or -1 for unlimited"))
		}
		// The daemon refuses memory above the stored swap unless swap is
		// in the same request — an unlimited -1 included, which it
		// compares as a number. The swap field still holds that value: it
		// is sent with the memory.
		if memSent && !swapSent && m > cur.MemorySwap {
			swapSent, u.SwapCarried = true, true
		}
	}
	if r > 0 && m > 0 && r > m {
		at := FieldReservation
		if !resSent {
			at = FieldMemory
		}
		return UpdateSpec{}, fieldErr(at, -1, fmt.Errorf("the reservation (%s) must not be above the memory limit (%s)", LimitBytes(r), LimitBytes(m)))
	}
	if memSent {
		req.Memory = m
	}
	if swapSent {
		req.MemorySwap = sw
	}
	if resSent {
		req.MemoryReservation = r
	}

	// The CPU mode is the container's.
	var cpus int64
	var cpusSet bool
	if !untouched(in.CPUs, pre.CPUs) {
		if cpus, cpusSet, err = ParseCPUs(in.CPUs); err != nil {
			return UpdateSpec{}, fieldErr(FieldCPUs, -1, err)
		}
	}
	if cpusSet && cpus != cur.NanoCPUs {
		if cur.QuotaMode() {
			return UpdateSpec{}, fieldErr(FieldCPUs, -1, errors.New("this container's CPU is set by its quota and period; the daemon does not allow a CPU count beside them"))
		}
		if hostCPUs > 0 && cpus > int64(hostCPUs)*1e9 {
			return UpdateSpec{}, fieldErr(FieldCPUs, -1, fmt.Errorf("the daemon has %d CPUs; a count above that is refused", hostCPUs))
		}
		req.NanoCPUs = cpus
	}
	var quota, period int64
	var quotaSet, periodSet bool
	if !untouched(in.CPUQuota, pre.CPUQuota) {
		if quota, quotaSet, err = ParseCPUQuota(in.CPUQuota); err != nil {
			return UpdateSpec{}, fieldErr(FieldCPUQuota, -1, err)
		}
	}
	if !untouched(in.CPUPeriod, pre.CPUPeriod) {
		if period, periodSet, err = ParseCPUPeriod(in.CPUPeriod); err != nil {
			return UpdateSpec{}, fieldErr(FieldCPUPeriod, -1, err)
		}
	}
	quotaSent := quotaSet && quota != cur.CPUQuota
	periodSent := periodSet && period != cur.CPUPeriod
	if (quotaSent || periodSent) && (cur.NanoCPUs > 0 || req.NanoCPUs != 0) {
		at := FieldCPUQuota
		if !quotaSent {
			at = FieldCPUPeriod
		}
		return UpdateSpec{}, fieldErr(at, -1, errors.New("this container's CPU is set by a count; the daemon does not allow a quota or period beside a CPU count"))
	}
	if quotaSent {
		req.CPUQuota = quota
	}
	if periodSent {
		req.CPUPeriod = period
	}

	if !untouched(in.Shares, pre.Shares) {
		shares, set, err := ParseShares(in.Shares)
		if err != nil {
			return UpdateSpec{}, fieldErr(FieldShares, -1, err)
		}
		if set && shares != cur.CPUShares {
			req.CPUShares = shares
		}
	}
	if !untouched(in.Cpuset, pre.Cpuset) {
		cpuset, set, err := ParseCpuset(in.Cpuset)
		if err != nil {
			return UpdateSpec{}, fieldErr(FieldCpuset, -1, err)
		}
		if set && cpuset != cur.CpusetCpus {
			req.CpusetCpus = cpuset
		}
	}
	var pids int64
	var pidsSet bool
	if !untouched(in.Pids, pre.Pids) {
		if pids, pidsSet, err = ParsePids(in.Pids); err != nil {
			return UpdateSpec{}, fieldErr(FieldPids, -1, err)
		}
	}
	if pidsSet && pids != cur.PidsLimit {
		v := pids
		if v == 0 {
			v = -1 // the daemon's "remove the limit"
		}
		req.PidsLimit = &v
	}

	// A restart policy the form cannot show (a daemon's name outside the
	// four) is pre-filled as it is, and left alone unless it is changed.
	restart := cur.Restart
	if !untouched(in.Restart, pre.Restart) {
		if restart, err = ParseRestart(in.Restart); err != nil {
			return UpdateSpec{}, fieldErr(FieldUpdateRestart, -1, err)
		}
	}
	if restart != cur.Restart {
		if cur.AutoRemove {
			return UpdateSpec{}, fieldErr(FieldUpdateRestart, -1, errors.New("this container is removed when it exits (--rm), and the daemon does not allow a restart policy with auto-remove"))
		}
		req.Restart = engine.RestartPolicy{Name: restart.Name, MaximumRetryCount: restart.MaximumRetryCount}
	}

	if req.IsEmpty() {
		return UpdateSpec{}, errors.New("nothing to change: every value is as the daemon reports it. An empty field leaves its value")
	}
	u.Changes = limitChanges(cur, *req, u.SwapCarried)
	return u, nil
}

// limitChanges are the request's values against the shown ones, as text,
// in the form's order. A carried swap is not a change.
func limitChanges(cur Limits, req engine.UpdateSpec, swapCarried bool) []LimitChange {
	var out []LimitChange
	add := func(f Field, name, old, new string) {
		out = append(out, LimitChange{Field: f, Name: name, Old: old, New: new})
	}
	if req.Memory != 0 {
		add(FieldMemory, "memory", MemoryText(cur.Memory), MemoryText(req.Memory))
	}
	if req.MemorySwap != 0 && !swapCarried {
		add(FieldSwap, "memory plus swap", SwapText(cur.MemorySwap), SwapText(req.MemorySwap))
	}
	if req.MemoryReservation != 0 {
		add(FieldReservation, "memory reservation", ReservationText(cur.MemoryReservation), ReservationText(req.MemoryReservation))
	}
	if req.NanoCPUs != 0 {
		add(FieldCPUs, "CPUs", CPUsText(cur.NanoCPUs), CPUsText(req.NanoCPUs))
	}
	if req.CPUQuota != 0 {
		add(FieldCPUQuota, "CPU quota", MicrosText(cur.CPUQuota), MicrosText(req.CPUQuota))
	}
	if req.CPUPeriod != 0 {
		add(FieldCPUPeriod, "CPU period", MicrosText(cur.CPUPeriod), MicrosText(req.CPUPeriod))
	}
	if req.CPUShares != 0 {
		add(FieldShares, "CPU shares", SharesText(cur.CPUShares), SharesText(req.CPUShares))
	}
	if req.CpusetCpus != "" {
		add(FieldCpuset, "cpuset", CpusetText(cur.CpusetCpus), CpusetText(req.CpusetCpus))
	}
	if req.PidsLimit != nil {
		add(FieldPids, "process limit", PidsText(cur.PidsLimit), PidsText(*req.PidsLimit))
	}
	if req.Restart.Name != "" {
		add(FieldUpdateRestart, "restart policy", RestartText(cur.Restart), RestartText(RestartSpec{Name: req.Restart.Name, MaximumRetryCount: req.Restart.MaximumRetryCount}))
	}
	return out
}

// ---- values as text --------------------------------------------------------

// LimitBytes is a byte count in binary units: 512 MiB, 1.5 GiB.
func LimitBytes(n int64) string {
	switch {
	case n >= gib:
		return trimUnit(float64(n)/float64(gib)) + " GiB"
	case n >= mib:
		return trimUnit(float64(n)/float64(mib)) + " MiB"
	case n >= kib:
		return trimUnit(float64(n)/float64(kib)) + " KiB"
	}
	return strconv.FormatInt(n, 10) + " B"
}

func trimUnit(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}

// MemoryText is a memory limit as the dialog names it.
func MemoryText(n int64) string {
	if n <= 0 {
		return "no limit"
	}
	return LimitBytes(n)
}

// SwapText is memory plus swap as the dialog names it.
func SwapText(n int64) string {
	switch {
	case n == -1:
		return "unlimited"
	case n <= 0:
		return "not set"
	}
	return LimitBytes(n)
}

// ReservationText is a memory reservation as the dialog names it.
func ReservationText(n int64) string {
	if n <= 0 {
		return "none"
	}
	return LimitBytes(n)
}

// CPUsText is a NanoCPUs value as the dialog names it.
func CPUsText(nano int64) string {
	if nano <= 0 {
		return "no limit"
	}
	return CPUsInput(nano) + " CPUs"
}

// MicrosText is a CFS quota or period.
func MicrosText(n int64) string {
	if n <= 0 {
		return "not set"
	}
	return strconv.FormatInt(n, 10) + " µs"
}

// SharesText is a CPU weight in shares.
func SharesText(n int64) string {
	if n <= 0 {
		return "default (1024)"
	}
	return strconv.FormatInt(n, 10)
}

// CpusetText is a cpuset.
func CpusetText(s string) string {
	if s == "" {
		return "any CPU"
	}
	return text(s)
}

// RestartText is a restart policy as text: the daemon's name is its own
// string, and is escaped.
func RestartText(r RestartSpec) string { return text(r.String()) }

// PidsText is a process limit; 0 and -1 are none.
func PidsText(n int64) string {
	if n <= 0 {
		return "no limit"
	}
	return strconv.FormatInt(n, 10)
}

// differences names every shown value the daemon now reports otherwise,
// old and new. AutoRemove is not a value the form edits: it cannot change.
func differences(shown, now Limits) []string {
	var out []string
	cmp := func(name, a, b string) {
		if a != b {
			out = append(out, fmt.Sprintf("%s was %s, is now %s", name, a, b))
		}
	}
	cmp("memory", MemoryText(shown.Memory), MemoryText(now.Memory))
	if shown.Memory != now.Memory && MemoryText(shown.Memory) == MemoryText(now.Memory) {
		out = append(out, fmt.Sprintf("memory was %d bytes, is now %d bytes", shown.Memory, now.Memory))
	}
	cmp("memory plus swap", SwapText(shown.MemorySwap), SwapText(now.MemorySwap))
	if shown.MemorySwap != now.MemorySwap && SwapText(shown.MemorySwap) == SwapText(now.MemorySwap) {
		out = append(out, fmt.Sprintf("memory plus swap was %d bytes, is now %d bytes", shown.MemorySwap, now.MemorySwap))
	}
	cmp("memory reservation", ReservationText(shown.MemoryReservation), ReservationText(now.MemoryReservation))
	if shown.MemoryReservation != now.MemoryReservation && ReservationText(shown.MemoryReservation) == ReservationText(now.MemoryReservation) {
		out = append(out, fmt.Sprintf("memory reservation was %d bytes, is now %d bytes", shown.MemoryReservation, now.MemoryReservation))
	}
	cmp("CPUs", CPUsText(shown.NanoCPUs), CPUsText(now.NanoCPUs))
	cmp("CPU quota", MicrosText(shown.CPUQuota), MicrosText(now.CPUQuota))
	cmp("CPU period", MicrosText(shown.CPUPeriod), MicrosText(now.CPUPeriod))
	cmp("CPU shares", SharesText(shown.CPUShares), SharesText(now.CPUShares))
	cmp("cpuset", CpusetText(shown.CpusetCpus), CpusetText(now.CpusetCpus))
	cmp("process limit", PidsText(shown.PidsLimit), PidsText(now.PidsLimit))
	cmp("restart policy", RestartText(shown.Restart), RestartText(now.Restart))
	return out
}
