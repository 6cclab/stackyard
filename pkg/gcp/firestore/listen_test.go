package firestore

import (
	"context"
	"slices"
	"strings"
	"testing"

	pb "cloud.google.com/go/firestore/apiv1/firestorepb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// A query that needs a missing index is refused on a listener's stream, and
// the stream's other targets still work.
func TestListenChecksIndexes(t *testing.T) {
	const database = "projects/my-project/databases/(default)"
	target := func(id int32, orders ...*pb.StructuredQuery_Order) *pb.ListenRequest {
		return &pb.ListenRequest{Database: database, TargetChange: &pb.ListenRequest_AddTarget{AddTarget: &pb.Target{
			TargetId: id,
			TargetType: &pb.Target_Query{Query: &pb.Target_QueryTarget{
				Parent: database + "/documents/users/bob",
				QueryType: &pb.Target_QueryTarget_StructuredQuery{StructuredQuery: &pb.StructuredQuery{
					From: []*pb.StructuredQuery_CollectionSelector{{CollectionId: "mentions"}}, OrderBy: orders,
				}},
			}},
		}}}
	}
	order := func(path string, d pb.StructuredQuery_Direction) *pb.StructuredQuery_Order {
		return &pb.StructuredQuery_Order{Field: &pb.StructuredQuery_FieldReference{FieldPath: path}, Direction: d}
	}
	needsIndex := target(1, order("read", pb.StructuredQuery_ASCENDING), order("createdAt", pb.StructuredQuery_DESCENDING))
	automatic := target(2, order("createdAt", pb.StructuredQuery_DESCENDING))

	for _, c := range []struct {
		name, auth string
		skip       bool
		wantCause  codes.Code
		wantSeen   []string // what reached the emulator: target, authorization, database
	}{
		{name: "checked", auth: "Bearer placeholder", wantCause: codes.FailedPrecondition, wantSeen: []string{"2 [Bearer owner] [" + database + "]"}},
		{name: "signed out", wantCause: codes.FailedPrecondition, wantSeen: []string{"2 [] [" + database + "]"}},
		{name: "checks off", auth: "Bearer placeholder", skip: true,
			wantSeen: []string{"1 [Bearer owner] [" + database + "]", "2 [Bearer owner] [" + database + "]"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := openWith(t, t.TempDir(), func(o *Options) { o.SkipIndexChecks = c.skip })
			conn, err := grpc.NewClient("passthrough:///"+strings.TrimPrefix(e.srv.URL, "http://"), grpc.WithTransportCredentials(insecure.NewCredentials()))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx = metadata.AppendToOutgoingContext(ctx, "google-cloud-resource-prefix", database)
			if c.auth != "" {
				ctx = metadata.AppendToOutgoingContext(ctx, "authorization", c.auth)
			}
			stream, err := pb.NewFirestoreClient(conn).Listen(ctx)
			if err != nil {
				t.Fatal(err)
			}
			add := func(r *pb.ListenRequest) *pb.TargetChange {
				t.Helper()
				if err := stream.Send(r); err != nil {
					t.Fatal(err)
				}
				res, err := stream.Recv()
				if err != nil {
					t.Fatal(err)
				}
				change := res.GetTargetChange()
				if !slices.Equal(change.GetTargetIds(), []int32{r.GetAddTarget().GetTargetId()}) {
					t.Fatalf("answer for another target: %v", res)
				}
				return change
			}

			change := add(needsIndex)
			if got := codes.Code(change.GetCause().GetCode()); got != c.wantCause {
				t.Errorf("query with no index: %v", change)
			}
			if refused := change.GetTargetChangeType() == pb.TargetChange_REMOVE; refused == c.skip {
				t.Errorf("query with no index: %v", change)
			}
			if !c.skip && !strings.Contains(change.GetCause().GetMessage(), "https://console.firebase.google.com/") {
				t.Errorf("no link to create the index: %q", change.GetCause().GetMessage())
			}
			if change := add(automatic); change.GetTargetChangeType() != pb.TargetChange_ADD {
				t.Errorf("query after it, on the same stream: %v", change)
			}
			e.emu.mu.Lock()
			defer e.emu.mu.Unlock()
			if !slices.Equal(e.emu.listens, c.wantSeen) {
				t.Errorf("the emulator got %q, want %q", e.emu.listens, c.wantSeen)
			}
		})
	}
}
