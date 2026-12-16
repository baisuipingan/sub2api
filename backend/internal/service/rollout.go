package service

// Local operations can keep running after an HTTP client disconnects.
// Drain only this process. Redis also contains requests on the new instance.
func (s *BrowserModelOperations) ActiveCount() int { return len(s.slots) }
func (s *NativeWebReadService) ActiveCount() int   { return len(s.slots) }

func (c *UsageBillingLaneCombiner) ActiveCount() int {
	count := 0
	for i := range c.shards {
		shard := &c.shards[i]
		shard.mu.Lock()
		count += len(shard.lanes)
		shard.mu.Unlock()
	}
	return count
}
