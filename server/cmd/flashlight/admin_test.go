package main

import (
	"crypto/tls"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/documenttest"
	"google.golang.org/protobuf/proto"

	"connectrpc.com/connect"
	adminv1 "github.com/anaregdesign/flashlight/pb/flashlight/admin/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/admin/v1/adminv1connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func TestAdminRPCWithMutualTLSAndOfflineRestore(t *testing.T) {
	const readerURI = "spiffe://flashlight.test/admin/reader"
	const operatorURI = "spiffe://flashlight.test/admin/operator"
	root := t.TempDir()
	database := filepath.Join(root, "db")
	archive := t.TempDir()
	initTestDatabase(t, database)
	serverCert, serverKey, serverRoots := writeLoopbackCertificate(t)
	ca := newTestClientCA(t, "spiffe://flashlight.test/issuers/clients")
	caFile := writeClientCAFile(t, ca.pem)
	now := time.Now()
	issue := func(uri string) tls.Certificate {
		return ca.issue(t, uri, now.Add(-time.Minute), now.Add(time.Hour))
	}
	appHTTP := newMTLSHTTPClient(t, serverRoots, issue(testDocumentClientURI))
	metricsHTTP := newMTLSHTTPClient(t, serverRoots, issue(testMetricsClientURI))
	probeHTTP := newMTLSHTTPClient(t, serverRoots, issue(testProbeClientURI))
	readerHTTP := newMTLSHTTPClient(t, serverRoots, issue(readerURI))
	operatorHTTP := newMTLSHTTPClient(t, serverRoots, issue(operatorURI))
	values := map[string]string{
		"FLASHLIGHT_DATA_DIR":                       database,
		"FLASHLIGHT_TLS_CERT_FILE":                  serverCert,
		"FLASHLIGHT_TLS_KEY_FILE":                   serverKey,
		"FLASHLIGHT_TLS_CLIENT_CA_FILE":             caFile,
		"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS":       fmt.Sprintf(`[%q]`, testDocumentClientURI),
		"FLASHLIGHT_TLS_METRICS_CLIENT_URIS":        fmt.Sprintf(`[%q]`, testMetricsClientURI),
		"FLASHLIGHT_TLS_PROBE_CLIENT_URIS":          fmt.Sprintf(`[%q]`, testProbeClientURI),
		"FLASHLIGHT_ADMIN_DIR":                      archive,
		"FLASHLIGHT_TLS_ADMIN_READER_CLIENT_URIS":   fmt.Sprintf(`[%q]`, readerURI),
		"FLASHLIGHT_TLS_ADMIN_OPERATOR_CLIENT_URIS": fmt.Sprintf(`[%q]`, operatorURI),
	}
	baseURL, stop := startMTLSServer(t, values)
	waitForMTLSReady(t, appHTTP, baseURL)
	reader := adminv1connect.NewAdminServiceClient(readerHTTP, baseURL)
	operator := adminv1connect.NewAdminServiceClient(operatorHTTP, baseURL)
	app := flashlightv1connect.NewDocumentServiceClient(appHTTP, baseURL)
	statusRequest := func() *connect.Request[adminv1.GetServerStatusRequest] {
		return connect.NewRequest(&adminv1.GetServerStatusRequest{})
	}
	for _, blocked := range []adminv1connect.AdminServiceClient{
		adminv1connect.NewAdminServiceClient(appHTTP, baseURL),
		adminv1connect.NewAdminServiceClient(metricsHTTP, baseURL),
		adminv1connect.NewAdminServiceClient(probeHTTP, baseURL),
	} {
		if _, err := blocked.GetServerStatus(t.Context(), statusRequest()); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("non-admin GetServerStatus: %v", err)
		}
	}
	if response, err := reader.GetServerStatus(t.Context(), statusRequest()); err != nil || response.Msg.GetFenced() {
		t.Fatalf("read-only GetServerStatus: %v, %v", response, err)
	}
	createRequest := func() *connect.Request[adminv1.StartIndexCreationRequest] {
		return connect.NewRequest(&adminv1.StartIndexCreationRequest{
			RequestId: "create-by-state",
			Index: &adminv1.IndexDefinition{
				Collection: "orders", Name: "by_state",
				Fields: []*adminv1.IndexField{{Path: &flashlightv1.FieldPath{Segments: []string{"state"}}, Type: adminv1.IndexFieldType_INDEX_FIELD_TYPE_STRING}},
			},
		})
	}
	if _, err := reader.StartIndexCreation(t.Context(), createRequest()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("read-only StartIndexCreation: %v", err)
	}
	created, err := operator.StartIndexCreation(t.Context(), createRequest())
	if err != nil {
		t.Fatal(err)
	}
	waitForAdminJob(t, reader, created.Msg.GetOperation().GetId())
	indexes, err := reader.ListIndexes(t.Context(), connect.NewRequest(&adminv1.ListIndexesRequest{Collection: "orders"}))
	if err != nil || len(indexes.Msg.GetIndexes()) != 1 || indexes.Msg.GetIndexes()[0].GetName() != "by_state" {
		t.Fatalf("live index catalog: %v, %v", indexes, err)
	}
	backupRequest := func() *connect.Request[adminv1.StartBackupRequest] {
		return connect.NewRequest(&adminv1.StartBackupRequest{RequestId: "backup-test"})
	}
	if _, err := reader.StartBackup(t.Context(), backupRequest()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("read-only StartBackup: %v", err)
	}

	body := []byte(`{"state":"pending"}`)
	before, err := app.Apply(t.Context(), connect.NewRequest(&flashlightv1.ApplyRequest{
		Batch: []*flashlightv1.Operation{maintenancePut("orders", "before", body)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := operator.StartIndexRebuild(t.Context(), connect.NewRequest(&adminv1.StartIndexRebuildRequest{
		RequestId: "rebuild-by-state", Collection: "orders", Name: "by_state",
	}))
	if err != nil {
		t.Fatal(err)
	}
	waitForAdminJob(t, reader, rebuilt.Msg.GetOperation().GetId())
	started, err := operator.StartBackup(t.Context(), backupRequest())
	if err != nil || started.Msg.GetOperation().GetActor() != operatorURI {
		t.Fatalf("StartBackup: %v, %v", started, err)
	}
	backupID := started.Msg.GetOperation().GetId()
	if _, err := app.Apply(t.Context(), connect.NewRequest(&flashlightv1.ApplyRequest{
		Batch: []*flashlightv1.Operation{maintenancePut("orders", "during", []byte(`{"state":"other"}`))},
	})); err != nil {
		t.Fatalf("Apply after backup was accepted: %v", err)
	}
	backup := waitForAdminJob(t, reader, backupID).GetBackup()
	if backup.GetId() != backupID || backup.GetCommittedSequence() == 0 {
		t.Fatalf("verified backup: %v", backup)
	}
	if _, err := app.Apply(t.Context(), connect.NewRequest(&flashlightv1.ApplyRequest{
		Batch: []*flashlightv1.Operation{maintenancePut("orders", "after", body)},
	})); err != nil {
		t.Fatal(err)
	}
	verify, err := operator.StartBackupVerification(t.Context(), connect.NewRequest(&adminv1.StartBackupVerificationRequest{
		RequestId: "verify-test", BackupId: backupID,
	}))
	if err != nil {
		t.Fatal(err)
	}
	verified := waitForAdminJob(t, reader, verify.Msg.GetOperation().GetId()).GetBackup()
	if verified.GetId() != backupID || verified.GetCommittedSequence() != backup.GetCommittedSequence() {
		t.Fatalf("backup after re-verification: %v", verified)
	}
	compaction, err := operator.StartCompaction(t.Context(), connect.NewRequest(&adminv1.StartCompactionRequest{RequestId: "compact-test"}))
	if err != nil {
		t.Fatal(err)
	}
	if result := waitForAdminJob(t, reader, compaction.Msg.GetOperation().GetId()).GetCompaction(); result == nil {
		t.Fatal("successful compaction is missing its result")
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}

	// Recovery uses the archive and a new volume while the original Server is down.
	restored := filepath.Join(root, "restored")
	if err := (tarpstore.Options{}).Restore(t.Context(), filepath.Join(archive, "backups", backupID), restored); err != nil {
		t.Fatal(err)
	}
	restoredValues := maps.Clone(values)
	restoredValues["FLASHLIGHT_DATA_DIR"] = restored
	delete(restoredValues, "FLASHLIGHT_ADMIN_DIR")
	delete(restoredValues, "FLASHLIGHT_TLS_ADMIN_READER_CLIENT_URIS")
	delete(restoredValues, "FLASHLIGHT_TLS_ADMIN_OPERATOR_CLIENT_URIS")
	restoredURL, _ := startMTLSServer(t, restoredValues)
	waitForMTLSReady(t, appHTTP, restoredURL)
	restoredAPI := flashlightv1connect.NewDocumentServiceClient(appHTTP, restoredURL)
	query, err := restoredAPI.Query(t.Context(), connect.NewRequest(&flashlightv1.QueryRequest{
		Collection: "orders", Index: "by_state",
		EqualPrefix: []*flashlightv1.Scalar{{Value: &flashlightv1.Scalar_StringValue{StringValue: "pending"}}},
	}))
	if err != nil || len(query.Msg.GetDocuments()) != 1 {
		t.Fatalf("restored Query: %v, %v", query, err)
	}
	restoredDocument := query.Msg.GetDocuments()[0]
	if restoredDocument.GetKey().GetId() != "before" || !proto.Equal(documenttest.Fields(restoredDocument), documenttest.Object(string(body))) ||
		restoredDocument.GetUpdateTime() == nil || !proto.Equal(restoredDocument.GetUpdateTime(), before.Msg.GetUpdateTime()) ||
		!proto.Equal(restoredDocument.GetCreateTime(), restoredDocument.GetUpdateTime()) {
		t.Fatalf("restored document: %v", restoredDocument)
	}
	if _, err := adminv1connect.NewAdminServiceClient(appHTTP, restoredURL).GetServerStatus(t.Context(), statusRequest()); connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Fatalf("disabled Admin API: %v", err)
	}

	reopenedURL, _ := startMTLSServer(t, values)
	waitForMTLSReady(t, appHTTP, reopenedURL)
	reopened := adminv1connect.NewAdminServiceClient(operatorHTTP, reopenedURL)
	replay, err := reopened.StartBackup(t.Context(), backupRequest())
	if err != nil || replay.Msg.GetOperation().GetId() != backupID || replay.Msg.GetOperation().GetState() != adminv1.OperationState_OPERATION_STATE_SUCCEEDED {
		t.Fatalf("replayed StartBackup after restart: %v, %v", replay, err)
	}
	backups, err := reopened.ListBackups(t.Context(), connect.NewRequest(&adminv1.ListBackupsRequest{}))
	if err != nil || len(backups.Msg.GetBackups()) != 1 || backups.Msg.GetBackups()[0].GetId() != backupID {
		t.Fatalf("backups after restart: %v, %v", backups, err)
	}
	dropped, err := reopened.StartIndexDrop(t.Context(), connect.NewRequest(&adminv1.StartIndexDropRequest{
		RequestId: "drop-by-state", Collection: "orders", Name: "by_state",
	}))
	if err != nil {
		t.Fatal(err)
	}
	waitForAdminJob(t, reopened, dropped.Msg.GetOperation().GetId())
	indexes, err = reopened.ListIndexes(t.Context(), connect.NewRequest(&adminv1.ListIndexesRequest{Collection: "orders"}))
	if err != nil || len(indexes.Msg.GetIndexes()) != 0 {
		t.Fatalf("index catalog after drop: %v, %v", indexes, err)
	}
}

func waitForAdminJob(t *testing.T, api adminv1connect.AdminServiceClient, id string) *adminv1.Operation {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		response, err := api.GetOperation(t.Context(), connect.NewRequest(&adminv1.GetOperationRequest{OperationId: id}))
		if err != nil {
			t.Fatal(err)
		}
		operation := response.Msg.GetOperation()
		switch operation.GetState() {
		case adminv1.OperationState_OPERATION_STATE_SUCCEEDED:
			return operation
		case adminv1.OperationState_OPERATION_STATE_RUNNING:
			time.Sleep(10 * time.Millisecond)
		default:
			t.Fatalf("operation %s failed: %v", id, operation)
		}
	}
	t.Fatalf("operation %s did not finish", id)
	return nil
}

func TestAdminDirectoryDisallowsDatabaseOverlap(t *testing.T) {
	root := t.TempDir()
	database := filepath.Join(root, "db")
	child := filepath.Join(database, "child")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(database, alias); err != nil {
		t.Fatal(err)
	}
	for _, overlapping := range []string{root, database, child, alias} {
		if _, err := resolveAdminDirectory(overlapping, database); err == nil {
			t.Errorf("allowed overlapping Admin directory %s", overlapping)
		}
	}
	if _, err := resolveAdminDirectory(t.TempDir(), database); err != nil {
		t.Fatalf("resolve separate Admin directory: %v", err)
	}
}

func TestAdminRequiresMutualTLSAndSeparateRoles(t *testing.T) {
	database := filepath.Join(t.TempDir(), "db")
	operatorURIs := fmt.Sprintf(`[%q]`, testDocumentClientURI)
	values := map[string]string{
		"FLASHLIGHT_DATA_DIR":                       database,
		"FLASHLIGHT_ADMIN_DIR":                      t.TempDir(),
		"FLASHLIGHT_TLS_ADMIN_OPERATOR_CLIENT_URIS": operatorURIs,
	}
	check := func(want string) {
		t.Helper()
		err := serve(t.Context(), testEnv(values), func(string, string) (net.Listener, error) {
			t.Fatal("opened a listener for an invalid Admin configuration")
			return nil, nil
		})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("Admin startup error = %v, want %q", err, want)
		}
	}
	check("mTLS requires")
	values["FLASHLIGHT_TLS_CERT_FILE"], values["FLASHLIGHT_TLS_KEY_FILE"], _ = writeLoopbackCertificate(t)
	values["FLASHLIGHT_TLS_CLIENT_CA_FILE"] = writeClientCAFile(t, newTestClientCA(t, testDocumentClientURI).pem)
	values["FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS"] = operatorURIs
	check("allowlists must be disjoint")
}
