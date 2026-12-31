package metrics

import (
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type queueSource struct {
	lifecycleSampleSource
	sample repository.AgentCommandQueueSummary
	err    error
}

func (s *queueSource) ListNodes(context.Context) ([]model.Node, error) {
	return []model.Node{{ID: 1, Name: "edge", Status: model.NodeStatusOnline}}, nil
}

func (s *queueSource) AgentQueueSummaries(context.Context) (map[uint]repository.AgentCommandQueueSummary, error) {
	return map[uint]repository.AgentCommandQueueSummary{1: s.sample}, s.err
}

func TestCollectorPreservesQueueUntilSuccessfulRefresh(t *testing.T) {
	m := New("test")
	source := &queueSource{err: errors.New("unavailable")}
	c := NewCollector(m, source, 0)
	c.collect(t.Context())
	if testutil.CollectAndCount(m.AgentCommandQueueDepth) != 0 || testutil.ToFloat64(m.AgentQueueLastSuccess) != 0 {
		t.Fatal("failed first sample published an empty queue")
	}
	if testutil.ToFloat64(m.NodeOnline.WithLabelValues("edge", "agent")) != 1 {
		t.Fatal("queue failure blocked node status refresh")
	}
	assertQueue := func(depth, running, timeouts float64) {
		t.Helper()
		got := [3]float64{
			testutil.ToFloat64(m.AgentCommandQueueDepth.WithLabelValues("edge", "agent")),
			testutil.ToFloat64(m.AgentCommandRunning.WithLabelValues("edge", "agent")),
			testutil.ToFloat64(m.AgentCommandTimeoutTotal.WithLabelValues("edge", "agent")),
		}
		if got != [3]float64{depth, running, timeouts} {
			t.Fatalf("unexpected agent queue sample: %v", got)
		}
	}
	source.err = nil
	source.sample = repository.AgentCommandQueueSummary{Depth: 30, Running: 9, Timeouts: 4}
	c.collect(t.Context())
	assertQueue(30, 9, 4)
	last := testutil.ToFloat64(m.AgentQueueLastSuccess)
	source.sample = repository.AgentCommandQueueSummary{}
	source.err = errors.New("transient error")
	c.collect(t.Context())
	assertQueue(30, 9, 4)
	if last == 0 || testutil.ToFloat64(m.AgentQueueLastSuccess) != last {
		t.Fatal("failed collection must not advance the last success timestamp")
	}
	source.err = nil
	c.collect(t.Context())
	assertQueue(0, 0, 0)
}
