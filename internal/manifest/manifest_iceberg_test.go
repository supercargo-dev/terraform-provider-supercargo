package manifest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeBigQueryHelpers_Slice1(t *testing.T) {
	t.Parallel()

	t.Run("NormalizeBigQueryStorageFormat", func(t *testing.T) {
		t.Parallel()

		sf, err := NormalizeBigQueryStorageFormat("")
		require.NoError(t, err)
		assert.Equal(t, "native", sf)

		sf, err = NormalizeBigQueryStorageFormat("  NATIVE ")
		require.NoError(t, err)
		assert.Equal(t, "native", sf)

		sf, err = NormalizeBigQueryStorageFormat(" Iceberg ")
		require.NoError(t, err)
		assert.Equal(t, "iceberg", sf)

		_, err = NormalizeBigQueryStorageFormat("delta Bearer ya29.secret-format-tok")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Bearer [REDACTED]")
		assert.NotContains(t, err.Error(), "ya29.secret-format-tok")
	})

	t.Run("ParseAndNormalizeBigQueryConnectionID", func(t *testing.T) {
		t.Parallel()

		fromResource, err := ParseAndNormalizeBigQueryConnectionID("projects/acme-prod/locations/europe-west1/connections/iceberg-conn")
		require.NoError(t, err)
		assert.Equal(t, "acme-prod.europe-west1.iceberg-conn", fromResource.DotID)
		assert.Equal(t, "projects/acme-prod/locations/europe-west1/connections/iceberg-conn", fromResource.ResourceName)
		assert.Equal(t, "acme-prod", fromResource.Project)
		assert.Equal(t, "europe-west1", fromResource.Location)
		assert.Equal(t, "iceberg-conn", fromResource.ShortID)

		fromDot, err := ParseAndNormalizeBigQueryConnectionID("acme-prod.europe-west1.iceberg-conn")
		require.NoError(t, err)
		assert.Equal(t, fromResource, fromDot)

		_, err = ParseAndNormalizeBigQueryConnectionID("bad/conn Bearer ya29.secret-conn-tok")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Bearer [REDACTED]")
		assert.NotContains(t, err.Error(), "ya29.secret-conn-tok")
	})

	t.Run("ParseAndNormalizeBigQueryStorageURI", func(t *testing.T) {
		t.Parallel()

		withPrefix, err := ParseAndNormalizeBigQueryStorageURI("gs://acme-iceberg-bucket/warehouse/orders/")
		require.NoError(t, err)
		assert.Equal(t, "gs://acme-iceberg-bucket/warehouse/orders", withPrefix.URI)
		assert.Equal(t, "acme-iceberg-bucket", withPrefix.Bucket)
		assert.Equal(t, "warehouse/orders", withPrefix.Prefix)

		rootBucket, err := ParseAndNormalizeBigQueryStorageURI("gs://acme-iceberg-bucket/")
		require.NoError(t, err)
		assert.Equal(t, "gs://acme-iceberg-bucket", rootBucket.URI)
		assert.Equal(t, "acme-iceberg-bucket", rootBucket.Bucket)
		assert.Equal(t, "", rootBucket.Prefix)

		_, err = ParseAndNormalizeBigQueryStorageURI("s3://acme-iceberg-bucket/Bearer ya29.secret-uri-tok")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Bearer [REDACTED]")
		assert.NotContains(t, err.Error(), "ya29.secret-uri-tok")
	})
}

func TestLoadCompiled_IcebergODPS_ViewAndDirectTable(t *testing.T) {
	t.Parallel()

	lockDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "views"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "ingress"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "contracts"), 0755))

	odpsYAML := `apiVersion: v1.1.0
kind: DataProduct
id: urn:supercargo:hub:product:orders
inputPorts:
  - name: orders_stream
    source: managed
outputPorts:
  - name: orders_replica
    contractUrn: urn:supercargo:hub:contract:orders-orders_replica:v1
    lens: replica
    sourceRef: orders_stream
    materialization: view
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: proj-1.europe-west1.conn-1
        storageUri: gs://iceberg-bucket-1/staging/orders/
        location: europe-west1
  - name: orders_direct
    contractUrn: urn:supercargo:hub:contract:orders-orders_direct:v1
    materialization: table
    physical:
      bigQuery:
        storage_format: iceberg
        connection_id: projects/proj-1/locations/europe-west1/connections/conn-1
        storage_uri: gs://iceberg-bucket-1/direct/orders
        location: europe-west1
`
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(odpsYAML), 0644))

	require.NoError(t, os.WriteFile(
		filepath.Join(lockDir, "views", "orders_replica.sql"),
		[]byte("CREATE OR REPLACE VIEW `proj-1.orders.orders_replica` AS SELECT order_id FROM `proj-1.orders_internal.orders_stream`;"),
		0644,
	))

	require.NoError(t, os.WriteFile(
		filepath.Join(lockDir, "ingress", "orders_stream.contract.yaml"),
		[]byte("meta:\n  urn: urn:supercargo:hub:contract:orders-internal-orders_stream:v1\n  data_asset: orders_stream\n"),
		0644,
	))

	inputSchema := `[{"name":"order_id","type":"STRING","mode":"REQUIRED"}]`
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "orders_internal.orders_stream.schema.json"), []byte(inputSchema), 0644))

	directSchema := `[{"name":"order_id","type":"STRING","mode":"REQUIRED"},{"name":"total_cents","type":"INT64","mode":"REQUIRED"}]`
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "orders_direct.schema.json"), []byte(directSchema), 0644))

	require.NoError(t, os.WriteFile(
		filepath.Join(lockDir, "contracts", "orders_replica.odcs.yaml"),
		[]byte("id: urn:supercargo:hub:contract:orders-orders_replica:v1\nname: orders_replica\n"),
		0644,
	))
	require.NoError(t, os.WriteFile(
		filepath.Join(lockDir, "contracts", "orders_direct.odcs.yaml"),
		[]byte("id: urn:supercargo:hub:contract:orders-orders_direct:v1\nname: orders_direct\n"),
		0644,
	))

	outputs, err := LoadCompiledOutputs(lockDir, "orders")
	require.NoError(t, err)
	require.Len(t, outputs, 2)

	viewOut, ok := outputs["urn:supercargo:hub:contract:orders-orders_replica:v1"]
	require.True(t, ok)
	assert.Equal(t, "orders_replica", viewOut.Name)
	assert.Equal(t, "view", viewOut.Materialization)
	assert.Equal(t, "replica", viewOut.Lens)
	assert.Equal(t, "iceberg", viewOut.StorageFormat)
	assert.Equal(t, "proj-1.europe-west1.conn-1", viewOut.ConnectionID)
	assert.Equal(t, "projects/proj-1/locations/europe-west1/connections/conn-1", viewOut.IcebergConnectionResourceName)
	assert.Equal(t, "conn-1", viewOut.IcebergConnectionShortID)
	assert.Equal(t, "proj-1", viewOut.IcebergConnectionProject)
	assert.Equal(t, "europe-west1", viewOut.IcebergConnectionLocation)
	assert.Equal(t, "iceberg-bucket-1", viewOut.IcebergBucket)
	assert.Equal(t, "gs://iceberg-bucket-1/staging/orders", viewOut.StorageURI)
	assert.Empty(t, viewOut.SchemaJSON, "Authorized View outputs must never populate SchemaJSON")
	assert.NotEmpty(t, viewOut.ViewQuery)

	directOut, ok := outputs["urn:supercargo:hub:contract:orders-orders_direct:v1"]
	require.True(t, ok)
	assert.Equal(t, "orders_direct", directOut.Name)
	assert.Equal(t, "table", directOut.Materialization)
	assert.Equal(t, "", directOut.Lens, "direct table outputs must not infer replica lens")
	assert.Equal(t, "iceberg", directOut.StorageFormat)
	assert.Equal(t, "proj-1.europe-west1.conn-1", directOut.ConnectionID)
	assert.Equal(t, "projects/proj-1/locations/europe-west1/connections/conn-1", directOut.IcebergConnectionResourceName)
	assert.Equal(t, "conn-1", directOut.IcebergConnectionShortID)
	assert.Equal(t, "proj-1", directOut.IcebergConnectionProject)
	assert.Equal(t, "europe-west1", directOut.IcebergConnectionLocation)
	assert.Equal(t, "iceberg-bucket-1", directOut.IcebergBucket)
	assert.Equal(t, "gs://iceberg-bucket-1/direct/orders", directOut.StorageURI)
	assert.JSONEq(t, directSchema, directOut.SchemaJSON)
	assert.Empty(t, directOut.ViewQuery)

	inputs, err := LoadCompiledInputs(lockDir, "orders")
	require.NoError(t, err)
	require.Len(t, inputs, 1, "direct table schema must not be synthesized as an input port")

	inPort, ok := inputs["urn:supercargo:hub:contract:orders-internal-orders_stream:v1"]
	require.True(t, ok)
	assert.Equal(t, "orders_stream", inPort.Name)
	assert.Equal(t, "iceberg", inPort.StorageFormat)
	assert.Equal(t, "proj-1.europe-west1.conn-1", inPort.ConnectionID)
	assert.Equal(t, "projects/proj-1/locations/europe-west1/connections/conn-1", inPort.IcebergConnectionResourceName)
	assert.Equal(t, "conn-1", inPort.IcebergConnectionShortID)
	assert.Equal(t, "proj-1", inPort.IcebergConnectionProject)
	assert.Equal(t, "europe-west1", inPort.IcebergConnectionLocation)
	assert.Equal(t, "iceberg-bucket-1", inPort.IcebergBucket)
	assert.Equal(t, "gs://iceberg-bucket-1/staging/orders", inPort.StorageURI)
}

func TestLoadCompiled_IcebergODPS_DirectTableOnlyWithoutViewsDir(t *testing.T) {
	t.Parallel()

	lockDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))

	odpsYAML := `apiVersion: v1.1.0
kind: DataProduct
id: urn:supercargo:hub:product:ledger
outputPorts:
  - name: ledger_entries
    contractUrn: urn:supercargo:hub:contract:ledger-ledger_entries:v1
    materialization: table
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: projects/p1/locations/us-central1/connections/lake-conn
        storageUri: gs://ledger-iceberg/tables/entries/
`
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(odpsYAML), 0644))
	require.NoError(t, os.WriteFile(
		filepath.Join(lockDir, "schemas", "ledger_entries.schema.json"),
		[]byte(`[{"name":"entry_id","type":"STRING","mode":"REQUIRED"}]`),
		0644,
	))

	outputs, err := LoadCompiledOutputs(lockDir, "ledger")
	require.NoError(t, err)
	require.Len(t, outputs, 1)

	out := outputs["urn:supercargo:hub:contract:ledger-ledger_entries:v1"]
	require.NotNil(t, out)
	assert.Equal(t, "table", out.Materialization)
	assert.Equal(t, "iceberg", out.StorageFormat)
	assert.Equal(t, "gs://ledger-iceberg/tables/entries", out.StorageURI)
	assert.JSONEq(t, `[{"name":"entry_id","type":"STRING","mode":"REQUIRED"}]`, out.SchemaJSON)

	inputs, err := LoadCompiledInputs(lockDir, "ledger")
	require.NoError(t, err)
	assert.Empty(t, inputs, "direct table schema without _internal. prefix must not synthesize an input")
}

func TestLoadCompiled_SingleInputFallbackAndNativeZeroDrift(t *testing.T) {
	t.Parallel()

	t.Run("single input non-transform fallback propagates Iceberg when sourceRef omitted", func(t *testing.T) {
		t.Parallel()
		lockDir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "views"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "ingress"), 0755))

		odpsYAML := `id: urn:supercargo:hub:product:events
input_ports:
  - name: raw_events
    source: managed
output_ports:
  - name: events_replica
    lens: replica
    physical:
      bigquery:
        storage_format: iceberg
        connection_id: p1.eu.c1
        storage_uri: gs://events-lake/raw_events
`
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(odpsYAML), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "views", "events_replica.sql"), []byte("SELECT 1;"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "ingress", "raw_events.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:events-internal-raw_events:v1\n  data_asset: raw_events\n"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "events_internal.raw_events.schema.json"), []byte(`[{"name":"id","type":"STRING"}]`), 0644))

		inputs, err := LoadCompiledInputs(lockDir, "events")
		require.NoError(t, err)
		require.Len(t, inputs, 1)
		in := inputs["urn:supercargo:hub:contract:events-internal-raw_events:v1"]
		require.NotNil(t, in)
		assert.Equal(t, "iceberg", in.StorageFormat)
		assert.Equal(t, "projects/p1/locations/eu/connections/c1", in.IcebergConnectionResourceName)
		assert.Equal(t, "gs://events-lake/raw_events", in.StorageURI)
	})

	t.Run("native lockfile produces native storage_format and empty Iceberg fields", func(t *testing.T) {
		t.Parallel()
		lockDir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "views"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "ingress"), 0755))

		odpsYAML := `id: urn:supercargo:hub:product:native_prod
input_ports:
  - name: raw_in
    source: managed
output_ports:
  - name: public_replica
    lens: replica
    source_ref: raw_in
`
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(odpsYAML), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "views", "public_replica.sql"), []byte("SELECT 1;"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "ingress", "raw_in.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:native_prod-internal-raw_in:v1\n  data_asset: raw_in\n"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "native_prod_internal.raw_in.schema.json"), []byte(`[{"name":"id","type":"STRING"}]`), 0644))

		outputs, err := LoadCompiledOutputs(lockDir, "native_prod")
		require.NoError(t, err)
		out := outputs["urn:supercargo:hub:contract:native_prod-public_replica:v1"]
		require.NotNil(t, out)
		assert.Equal(t, "native", out.StorageFormat)
		assert.Empty(t, out.ConnectionID)
		assert.Empty(t, out.IcebergConnectionResourceName)
		assert.Empty(t, out.IcebergBucket)
		assert.Empty(t, out.StorageURI)
		assert.Empty(t, out.SchemaJSON)

		inputs, err := LoadCompiledInputs(lockDir, "native_prod")
		require.NoError(t, err)
		in := inputs["urn:supercargo:hub:contract:native_prod-internal-raw_in:v1"]
		require.NotNil(t, in)
		assert.Equal(t, "native", in.StorageFormat)
		assert.Empty(t, in.ConnectionID)
		assert.Empty(t, in.IcebergConnectionResourceName)
		assert.Empty(t, in.IcebergBucket)
		assert.Empty(t, in.StorageURI)
	})
}
