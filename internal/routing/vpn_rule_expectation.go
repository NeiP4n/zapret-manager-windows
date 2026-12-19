package routing

// VPNRuleExpectation is the exact enabled and disabled rule set read by the
// caller before asking to replace it. A stale snapshot must never overwrite
// a more recent edit, including an edit to just the disabled rules.
type VPNRuleExpectation struct {
	Buckets VPNBuckets
	Off     VPNBuckets
}

func (x VPNRuleExpectation) matches(buckets, off VPNBuckets) bool {
	return x.Buckets == buckets && x.Off == off
}
