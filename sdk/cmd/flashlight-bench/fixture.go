package main

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"strconv"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdk"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	queryIndex   = "by_tenant_updated"
	fixtureEpoch = int64(1735689600) // 2025-01-01T00:00:00Z
)

var (
	orderStatuses = [...]string{"pending", "processing", "shipped", "delivered"}
	eventTypes    = [...]string{"page_viewed", "item_viewed", "checkout_started", "purchase_completed"}
)

func prepareFixture(ctx context.Context, c options, client *sdk.Client, stderr io.Writer) error {
	if c.scenario == "batch-ingest" {
		return nil
	}
	page, err := client.List(ctx, sdk.Collection(c.collection), 1, "", sdk.DocumentMask{})
	if err != nil {
		return fmt.Errorf("check fixture collection %s: %w", c.collection, err)
	}
	if len(page.Documents) != 0 {
		return fmt.Errorf("fixture collection %s already contains documents; use a fresh collection or -skip-setup for a matching fixture", c.collection)
	}
	if c.indexed() {
		_, err := client.Query(ctx, sdk.Query{
			Collection: sdk.Collection(c.collection), Index: queryIndex,
			EqualPrefix: []*flashlightv1.Scalar{{Value: &flashlightv1.Scalar_StringValue{StringValue: tenant(0)}}},
			NextRange: &flashlightv1.Range{Lower: &flashlightv1.Scalar{
				Value: &flashlightv1.Scalar_TimestampValue{TimestampValue: &timestamppb.Timestamp{Seconds: fixtureEpoch}},
			}},
			PageSize: 1,
		})
		if err != nil {
			return fmt.Errorf("check bootstrap index %s: %w", queryIndex, err)
		}
	}
	fmt.Fprintf(stderr, "seeding %d documents in %s\n", c.documents, c.collection)
	scratch := make([]byte, c.payloadBytes)
	batch := make([]sdk.Operation, 0, c.batchSize)
	insert := sdk.Exists(false)
	for offset := 0; offset < c.documents; {
		batch = batch[:0]
		end := offset + min(c.batchSize, c.documents-offset)
		for i := offset; i < end; i++ {
			payload := makePayload(rand.NewPCG(c.seed, uint64(i)), scratch)
			var body *flashlightv1.MapValue
			switch c.scenario {
			case "hot-transaction":
				body = inventoryBody(i, payload)
			case "rolling-retention":
				body = eventBody(uint64(i), i%32, payload)
			default:
				body = orderBody(c, i, payload)
			}
			batch = append(batch, sdk.TypedPutOperation(c.documentKey(i), body, insert))
		}
		if _, err := client.Apply(ctx, batch...); err != nil {
			return fmt.Errorf("seed documents %d through %d: %w", offset, end-1, err)
		}
		offset = end
	}
	return nil
}

func (c options) documentKey(number int) sdk.Key {
	return sdk.Key{Collection: sdk.Collection(c.collection), ID: sdk.ID(fmt.Sprintf("doc-%012d", number))}
}

func (c options) tenants() int {
	return min(32, max(1, c.documents/(3*c.pageSize)))
}

func tenant(number int) string {
	return "tenant-" + strconv.Itoa(number)
}

func stringValue(value string) *flashlightv1.Value {
	return &flashlightv1.Value{Kind: &flashlightv1.Value_StringValue{StringValue: value}}
}

func integerValue(value int64) *flashlightv1.Value {
	return &flashlightv1.Value{Kind: &flashlightv1.Value_IntegerValue{IntegerValue: value}}
}

func timestampValue(value int64) *flashlightv1.Value {
	return &flashlightv1.Value{Kind: &flashlightv1.Value_TimestampValue{TimestampValue: &timestamppb.Timestamp{Seconds: value}}}
}

func mapValue(fields map[string]*flashlightv1.Value) *flashlightv1.Value {
	return &flashlightv1.Value{Kind: &flashlightv1.Value_MapValue{MapValue: &flashlightv1.MapValue{Fields: fields}}}
}

func orderBody(c options, number int, payload string) *flashlightv1.MapValue {
	return &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
		"tenant":      stringValue(tenant(number % c.tenants())),
		"updated_at":  timestampValue(fixtureEpoch + int64(number)),
		"status":      stringValue(orderStatuses[number%len(orderStatuses)]),
		"total_cents": integerValue(299 + int64(number%10000)),
		"views":       integerValue(0),
		"customer": mapValue(map[string]*flashlightv1.Value{
			"id":      stringValue("customer-" + strconv.Itoa(number%1000)),
			"country": stringValue("JP"),
		}),
		"metadata": mapValue(map[string]*flashlightv1.Value{
			"channel":   stringValue("web"),
			"last_seen": timestampValue(fixtureEpoch),
		}),
		"payload": stringValue(payload),
	}}
}

func inventoryBody(number int, payload string) *flashlightv1.MapValue {
	return &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
		"sku":       stringValue("product-" + strconv.Itoa(number/8)),
		"warehouse": stringValue("warehouse-" + strconv.Itoa(number%8)),
		"stock":     integerValue(1_000_000_000),
		"payload":   stringValue(payload),
	}}
}

func eventBody(number uint64, tenantNumber int, payload string) *flashlightv1.MapValue {
	return &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
		"kind":        stringValue(eventTypes[number%uint64(len(eventTypes))]),
		"tenant":      stringValue(tenant(tenantNumber)),
		"received_at": timestampValue(fixtureEpoch + int64(number%2_000_000_000)),
		"session":     stringValue(strconv.FormatUint(number/4, 36)),
		"payload":     stringValue(payload),
	}}
}

// Generate distinct, reproducible strings so page compression sees varied bodies.
func makePayload(source *rand.PCG, scratch []byte) string {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz-_"
	for offset := 0; offset < len(scratch); offset += 10 {
		word := source.Uint64()
		for i := offset; i < min(offset+10, len(scratch)); i++ {
			scratch[i] = alphabet[word&63]
			word >>= 6
		}
	}
	return string(scratch)
}
