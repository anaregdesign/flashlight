// A loopback mTLS peer for the packed JavaScript SDK. Serve the real Connect
// handlers with deterministic replies until the test process closes stdin.
package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func encode(kind string, data []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: data}))
}

func main() {
	key := must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	client := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "sdk-test"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	cert := must(x509.CreateCertificate(rand.Reader, client, client, &key.PublicKey, key))
	pool := x509.NewCertPool()
	pool.AddCert(must(x509.ParseCertificate(cert)))
	_, handler := pbconnect.NewDocumentServiceHandler(&service{})
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{ClientCAs: pool, ClientAuth: tls.RequireAndVerifyClientCert, MinVersion: tls.VersionTLS13}
	server.StartTLS()
	defer server.Close()
	if err := json.NewEncoder(os.Stdout).Encode(map[string]string{
		"baseUrl": server.URL,
		"ca":      encode("CERTIFICATE", server.Certificate().Raw),
		"cert":    encode("CERTIFICATE", cert),
		"key":     encode("PRIVATE KEY", must(x509.MarshalPKCS8PrivateKey(key))),
	}); err != nil {
		panic(err)
	}
	io.Copy(io.Discard, os.Stdin)
}

type service struct{ unknownSeen atomic.Bool }

const large = 1<<53 + 1

var (
	updated  = &timestamppb.Timestamp{Seconds: 1700000000, Nanos: 123456000}
	nameMask = &pb.DocumentMask{FieldPaths: []*pb.FieldPath{{Segments: []string{"name"}}}}
	token    = bytes.Repeat([]byte{2}, 32)
)

func invalid() error {
	return connect.NewError(connect.CodeInvalidArgument, errors.New("unexpected fixture request"))
}

func document(key *pb.DocumentKey, mask *pb.DocumentMask) (*pb.Document, error) {
	if key.GetCollection() == "" || key.GetId() == "" {
		return nil, invalid()
	}
	doc := &pb.Document{Key: key, CreateTime: updated, UpdateTime: updated, Fields: map[string]*pb.Value{}}
	if key.Id == "ttl" {
		doc.ExpireTime = updated
	}
	if mask == nil {
		doc.Fields["visits"] = &pb.Value{Kind: &pb.Value_IntegerValue{IntegerValue: large}}
	} else if len(mask.FieldPaths) == 0 {
		return doc, nil
	} else if !proto.Equal(mask, nameMask) {
		return nil, invalid()
	}
	doc.Fields["name"] = &pb.Value{Kind: &pb.Value_StringValue{StringValue: "Aki"}}
	return doc, nil
}

func (*service) Get(_ context.Context, req *connect.Request[pb.GetRequest]) (*connect.Response[pb.GetResponse], error) {
	if req.Msg.Namespace != "blog" {
		return nil, invalid()
	}
	if req.Msg.Key.GetId() == "missing" {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("missing document"))
	}
	doc, err := document(req.Msg.Key, req.Msg.Mask)
	return connect.NewResponse(&pb.GetResponse{Document: doc}), err
}

func (*service) BatchGet(_ context.Context, req *connect.Request[pb.BatchGetRequest]) (*connect.Response[pb.BatchGetResponse], error) {
	if req.Msg.Namespace != "blog" {
		return nil, invalid()
	}
	res := &pb.BatchGetResponse{}
	for _, key := range req.Msg.Keys {
		result := &pb.BatchGetResult{}
		if key.Id == "missing" {
			result.Result = &pb.BatchGetResult_Missing{Missing: key}
		} else {
			doc, err := document(key, req.Msg.Mask)
			if err != nil {
				return nil, err
			}
			result.Result = &pb.BatchGetResult_Found{Found: doc}
		}
		res.Results = append(res.Results, result)
	}
	return connect.NewResponse(res), nil
}

func page(namespace, collection, pageToken string, mask *pb.DocumentMask) ([]*pb.Document, string, error) {
	if namespace != "blog" {
		return nil, "", invalid()
	}
	if pageToken == "next" {
		return nil, "", nil
	}
	doc, err := document(&pb.DocumentKey{Collection: collection, Id: "001"}, mask)
	return []*pb.Document{doc}, "next", err
}

func (*service) List(_ context.Context, req *connect.Request[pb.ListRequest]) (*connect.Response[pb.ListResponse], error) {
	m := req.Msg
	docs, next, err := page(m.Namespace, m.Collection, m.PageToken, m.Mask)
	return connect.NewResponse(&pb.ListResponse{Documents: docs, NextPageToken: next}), err
}

func (*service) Query(_ context.Context, req *connect.Request[pb.QueryRequest]) (*connect.Response[pb.QueryResponse], error) {
	m := req.Msg
	if m.Index != "by-name" || len(m.EqualPrefix) != 1 || m.EqualPrefix[0].GetStringValue() != "Aki" ||
		m.NextRange.GetLower().GetIntegerValue() != 1 || m.NextRange.GetUpper().GetIntegerValue() != 2 {
		return nil, invalid()
	}
	docs, next, err := page(m.Namespace, m.Collection, m.PageToken, m.Mask)
	return connect.NewResponse(&pb.QueryResponse{Documents: docs, NextPageToken: next}), err
}

func (s *service) Apply(_ context.Context, req *connect.Request[pb.ApplyRequest]) (*connect.Response[pb.ApplyResponse], error) {
	if req.Msg.Namespace != "blog" || len(req.Msg.Batch) == 0 {
		return nil, invalid()
	}
	if b := req.Msg.Batch; b[0].Key.GetId() == "guard" {
		if len(b) != 3 || b[0].GetCheck() == nil || !b[0].CurrentDocument.GetExists() ||
			b[1].GetPut().GetBody().GetFields()["visits"].GetIntegerValue() != large ||
			b[2].GetDelete() == nil || !proto.Equal(b[2].CurrentDocument.GetUpdateTime(), updated) {
			return nil, invalid()
		}
	}
	res := &pb.ApplyResponse{}
	for _, op := range req.Msg.Batch {
		if op.Key.GetId() == "unknown" {
			if s.unknownSeen.Swap(true) {
				return nil, connect.NewError(connect.CodeInternal, errors.New("replayed uncertain write"))
			}
			err := connect.NewError(connect.CodeUnavailable, errors.New("commit outcome unknown"))
			err.AddDetail(must(connect.NewErrorDetail(&pb.CommitOutcomeUnknown{})))
			return nil, err
		}
		if put := op.GetPut(); put != nil {
			if op.Key.GetId() == "ttl" && !proto.Equal(put.ExpireTime, updated) {
				return nil, invalid()
			}
			if op.Key.GetId() == "conditional" {
				want := &pb.Precondition{ConditionType: &pb.Precondition_Exists{Exists: false}}
				if put.UpdateMask != nil {
					if !proto.Equal(put.UpdateMask, nameMask) {
						return nil, invalid()
					}
					want.ConditionType = &pb.Precondition_UpdateTime{UpdateTime: updated}
				}
				if put.Body.GetFields()["name"].GetStringValue() == "" || !proto.Equal(op.CurrentDocument, want) {
					return nil, invalid()
				}
			}
			res.UpdateTime = updated
		} else if op.GetDelete() == nil && (op.GetCheck() == nil || op.CurrentDocument == nil) {
			return nil, invalid()
		}
	}
	return connect.NewResponse(res), nil
}

func (*service) Count(_ context.Context, req *connect.Request[pb.CountRequest]) (*connect.Response[pb.CountResponse], error) {
	m := req.Msg
	if m.Namespace != "blog" || m.Collection != "users" || m.Index != "names" || len(m.Tuple) != 1 || m.Tuple[0].GetStringValue() != "Aki" {
		return nil, invalid()
	}
	return connect.NewResponse(&pb.CountResponse{Count: large}), nil
}

func (*service) WatchChanges(ctx context.Context, req *connect.Request[pb.WatchChangesRequest], stream *connect.ServerStream[pb.WatchChangesResponse]) error {
	m := req.Msg
	if m.Namespace != "blog" || m.Partition != 131071 {
		return invalid()
	}
	switch m.Consumer {
	case "expired":
		return stream.Send(&pb.WatchChangesResponse{OffsetExpired: true, OldestOffset: 1, EndOffset: 2})
	case "test", "idle":
	default:
		return invalid()
	}
	if err := stream.Send(&pb.WatchChangesResponse{NextOffset: large - 1, EndOffset: large - 1}); err != nil {
		return err
	}
	if m.Consumer == "idle" {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
			return invalid()
		}
	}
	return stream.Send(&pb.WatchChangesResponse{
		NextOffset: large - 1, EndOffset: large, AckToken: token,
		Changes: []*pb.DocumentChange{{
			Key: &pb.DocumentKey{Collection: "users", Id: "001"}, UpdateTime: updated,
			EventId: bytes.Repeat([]byte{1}, 32), Offset: large - 1,
		}},
	})
}

func (*service) AckChanges(_ context.Context, req *connect.Request[pb.AckChangesRequest]) (*connect.Response[pb.AckChangesResponse], error) {
	m := req.Msg
	if m.Namespace != "blog" || m.Consumer != "test" || m.Partition != 131071 || !bytes.Equal(m.AckToken, token) {
		return nil, invalid()
	}
	return connect.NewResponse(&pb.AckChangesResponse{NextOffset: large}), nil
}
