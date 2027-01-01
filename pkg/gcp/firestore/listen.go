package firestore

import (
	"errors"
	"io"
	"strings"
	"sync"

	pb "cloud.google.com/go/firestore/apiv1/firestorepb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	_ "google.golang.org/grpc/encoding/gzip" // a client may compress what it sends
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// maxMessage is as large a message as a listener passes on, either way. A
// document is at most 1 MiB, so it's only a limit on what gRPC would buffer.
const maxMessage = 32 << 20

// listenServer serves a gRPC listener through the emulator. The emulator
// doesn't check indexes, and a query can join a stream at any time, so each
// query is checked here as it's added.
type listenServer struct {
	pb.UnimplementedFirestoreServer
	s *Service
}

func (l *listenServer) Listen(client pb.Firestore_ListenServer) error {
	ctx := client.Context()
	// The address is literal: passthrough keeps gRPC from looking it up.
	conn, err := grpc.NewClient("passthrough:///"+ctx.Value(addrKey{}).(string),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(maxMessage)))
	if err != nil {
		return err
	}
	defer conn.Close()
	md, _ := metadata.FromIncomingContext(ctx)
	md = md.Copy()
	for k := range md {
		// gRPC sets these itself for the emulator's stream.
		if strings.HasPrefix(k, ":") || strings.HasPrefix(k, "grpc-") || k == "content-type" || k == "user-agent" || k == "te" {
			delete(md, k)
		}
	}
	delete(md, "authorization")
	if auth, _ := ctx.Value(authKey{}).(string); auth != "" {
		md.Set("authorization", auth)
	}
	emulator, err := pb.NewFirestoreClient(conn).Listen(metadata.NewOutgoingContext(ctx, md))
	if err != nil {
		return err
	}

	var mu sync.Mutex // both directions answer the client
	send := func(r *pb.ListenResponse) error {
		mu.Lock()
		defer mu.Unlock()
		return client.Send(r)
	}
	go func() {
		for {
			r, err := client.Recv()
			if err != nil { // the client is done, or gone and ctx ends the emulator's stream
				_ = emulator.CloseSend()
				return
			}
			if refused := l.s.refusedTarget(r); refused != nil {
				err = send(refused)
			} else {
				err = emulator.Send(r)
			}
			if err != nil { // Recv below returns why
				return
			}
		}
	}()
	for {
		r, err := emulator.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := send(r); err != nil {
			return err
		}
	}
}

// refusedTarget is the answer to a request that adds a query with no index:
// the target is removed, with the error as its cause. The stream's other
// targets go on, as in Firestore.
func (s *Service) refusedTarget(r *pb.ListenRequest) *pb.ListenResponse {
	t := r.GetAddTarget()
	query := t.GetQuery().GetStructuredQuery()
	if query == nil {
		return nil
	}
	err := s.requireIndex(databaseOf(t.GetQuery().GetParent()), query, nil)
	if err == nil {
		return nil
	}
	return &pb.ListenResponse{ResponseType: &pb.ListenResponse_TargetChange{TargetChange: &pb.TargetChange{
		TargetChangeType: pb.TargetChange_REMOVE,
		TargetIds:        []int32{t.GetTargetId()},
		Cause:            status.Convert(err).Proto(),
	}}}
}
