package service

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type discoveryNodeLookup struct {
	repository.NodeRepository
	node    *model.Node
	err     error
	queries int
}

func (r *discoveryNodeLookup) FindByID(context.Context, uint) (*model.Node, error) {
	r.queries++
	return r.node, r.err
}

type discoveryLocal struct{ calls int }

func (e *discoveryLocal) LookPath(name string) (string, error) { e.calls++; return name, nil }
func (e *discoveryLocal) Run(_ context.Context, _ string, _ []string, opts backup.CommandOptions) error {
	_, err := io.WriteString(opts.Stdout, "local_db\n")
	return err
}

type discoveryRemote struct{ nodeID uint }

func (r *discoveryRemote) EnqueueCommand(_ context.Context, nodeID uint, kind string, _ any) (uint, error) {
	if kind != model.AgentCommandTypeDiscoverDB {
		return 0, errors.New("unexpected command")
	}
	r.nodeID = nodeID
	return 8, nil
}
func (r *discoveryRemote) WaitForCommandResult(context.Context, uint, time.Duration) (*model.AgentCommand, error) {
	return &model.AgentCommand{Status: model.AgentCommandStatusSucceeded, Result: `{"databases":["remote_db"]}`}, nil
}

func TestDatabaseDiscoveryExplicitNodeNeverFallsBack(t *testing.T) {
	ctx := t.Context()
	local := &discoveryLocal{}
	remote := &discoveryRemote{}
	s := NewDatabaseDiscoveryService(local)
	input := DatabaseDiscoverInput{Type: "mysql", NodeID: 5, Host: "db.invalid", Port: 3306, User: "tester", Password: "test-only"}
	check := func() {
		t.Helper()
		if _, err := s.Discover(ctx, input); err == nil || local.calls != 0 || remote.nodeID != 0 {
			t.Fatal("unresolved node should not contact a database")
		}
	}
	check()
	nodes := &discoveryNodeLookup{}
	s.SetClusterDependencies(nodes, remote)
	check()
	nodes.err = errors.New("query failed")
	check()
	nodes.err = nil
	nodes.node = &model.Node{ID: 5, Status: model.NodeStatusOffline}
	check()
	nodes.node.Status = model.NodeStatusOnline
	s.SetClusterDependencies(nodes, nil)
	check()
	s.SetClusterDependencies(nodes, remote)
	nodes.queries = 0
	got, err := s.Discover(ctx, input)
	if err != nil || nodes.queries != 1 || remote.nodeID != 5 || local.calls != 0 || len(got.Databases) != 1 || got.Databases[0] != "remote_db" {
		t.Fatalf("wrong remote route: %v", err)
	}
	nodes.node.IsLocal = true
	for _, id := range []uint{5, 0} {
		input.NodeID = id
		got, err = s.Discover(ctx, input)
		if err != nil || len(got.Databases) != 1 || got.Databases[0] != "local_db" {
			t.Fatalf("wrong local route: %v", err)
		}
	}
	if local.calls != 2 {
		t.Errorf("local calls: %d", local.calls)
	}
}
