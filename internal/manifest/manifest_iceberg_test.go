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

		formatVal := "test-format-val"
		_, err = NormalizeBigQueryStorageFormat("delta " + testBearerHeader(formatVal))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Bearer [REDACTED]")
		assert.NotContains(t, err.Error(), formatVal)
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

		connVal := "test-conn-val"
		_, err = ParseAndNormalizeBigQueryConnectionID("bad/conn " + testBearerHeader(connVal))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Bearer [REDACTED]")
		assert.NotContains(t, err.Error(), connVal)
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

		uriVal := "test-uri-val"
		_, err = ParseAndNormalizeBigQueryStorageURI("s3://acme-iceberg-bucket/" + testBearerHeader(uriVal))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Bearer [REDACTED]")
		assert.NotContains(t, err.Error(), uriVal)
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

func TestLoadCompiled_RealSCBuildIcebergFixture(t *testing.T) {
	t.Parallel()

	lockDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "views"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "ingress"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "contracts"), 0755))

	// Simulates real #1562 `sc build` lockfile output: mixed Iceberg views sharing sourceRef,
	// direct Iceberg TABLE output, native input/output, camelCase + snake_case aliases, and top-level location.
	odpsYAML := `apiVersion: v1.1.0
kind: DataProduct
id: urn:supercargo:hub:product:commerce-lake
location: europe-west1
inputPorts:
  - name: orders_raw
    source: pubsub://managed
    contractUrn: urn:supercargo:hub:contract:commerce_lake-internal-orders_raw:v1
  - name: audit_events
    source: managed
    contractUrn: urn:supercargo:hub:contract:commerce_lake-internal-audit_events:v1
outputPorts:
  - name: orders_replica
    contractUrn: urn:supercargo:hub:contract:commerce_lake-orders_replica:v1
    lens: replica
    sourceRef: orders_raw
    materialization: view
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: proj-lake.europe-west1.biglake-iceberg
        storageUri: gs://commerce-lake-iceberg/staging/orders_raw/
  - name: orders_cdc
    contractUrn: urn:supercargo:hub:contract:commerce_lake-orders_cdc:v1
    lens: cdc
    sourceRef: orders_raw
    materialization: view
    physical:
      bigQuery:
        storage_format: iceberg
        connection_id: projects/proj-lake/locations/europe-west1/connections/biglake-iceberg
        storage_uri: gs://commerce-lake-iceberg/staging/orders_raw
  - name: orders_mart
    contractUrn: urn:supercargo:hub:contract:commerce_lake-orders_mart:v1
    materialization: table
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: proj-lake.europe-west1.biglake-iceberg
        storageUri: gs://commerce-lake-iceberg/marts/orders_mart/
  - name: audit_replica
    contractUrn: urn:supercargo:hub:contract:commerce_lake-audit_replica:v1
    lens: replica
    sourceRef: audit_events
    materialization: view
    physical:
      bigQuery:
        storage_format: native
`
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(odpsYAML), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "views", "orders_replica.sql"), []byte("SELECT * FROM `proj-lake.commerce_lake_internal.orders_raw`;"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "views", "orders_cdc.sql"), []byte("SELECT * FROM `proj-lake.commerce_lake_internal.orders_raw`;"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "views", "audit_replica.sql"), []byte("SELECT * FROM `proj-lake.commerce_lake_internal.audit_events`;"), 0644))

	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "ingress", "orders_raw.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:commerce_lake-internal-orders_raw:v1\n  data_asset: orders_raw\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "ingress", "audit_events.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:commerce_lake-internal-audit_events:v1\n  data_asset: audit_events\n"), 0644))

	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "commerce_lake_internal.orders_raw.schema.json"), []byte(`[{"name":"id","type":"STRING","mode":"REQUIRED"}]`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "commerce_lake_internal.audit_events.schema.json"), []byte(`[{"name":"id","type":"STRING","mode":"REQUIRED"}]`), 0644))
	martSchema := `[{"name":"order_id","type":"STRING","mode":"REQUIRED"},{"name":"revenue_eur","type":"NUMERIC","mode":"NULLABLE"}]`
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "orders_mart.schema.json"), []byte(martSchema), 0644))

	loc, err := LoadCompiledLocation(lockDir)
	require.NoError(t, err)
	assert.Equal(t, "europe-west1", loc)

	outputs, err := LoadCompiledOutputs(lockDir, "commerce_lake")
	require.NoError(t, err)
	require.Len(t, outputs, 4)

	rep := outputs["urn:supercargo:hub:contract:commerce_lake-orders_replica:v1"]
	cdc := outputs["urn:supercargo:hub:contract:commerce_lake-orders_cdc:v1"]
	mart := outputs["urn:supercargo:hub:contract:commerce_lake-orders_mart:v1"]
	audit := outputs["urn:supercargo:hub:contract:commerce_lake-audit_replica:v1"]
	require.NotNil(t, rep)
	require.NotNil(t, cdc)
	require.NotNil(t, mart)
	require.NotNil(t, audit)

	assert.Equal(t, "gs://commerce-lake-iceberg/staging/orders_raw", rep.StorageURI)
	assert.Equal(t, rep.StorageURI, cdc.StorageURI)
	assert.Equal(t, rep.IcebergConnectionResourceName, cdc.IcebergConnectionResourceName)
	assert.Equal(t, "europe-west1", rep.Location)
	assert.Empty(t, rep.SchemaJSON)
	assert.Empty(t, cdc.SchemaJSON)

	assert.Equal(t, "table", mart.Materialization)
	assert.Equal(t, "iceberg", mart.StorageFormat)
	assert.Equal(t, "gs://commerce-lake-iceberg/marts/orders_mart", mart.StorageURI)
	assert.JSONEq(t, martSchema, mart.SchemaJSON)

	assert.Equal(t, "native", audit.StorageFormat)
	assert.Empty(t, audit.ConnectionID)
	assert.Empty(t, audit.StorageURI)

	inputs, err := LoadCompiledInputs(lockDir, "commerce_lake")
	require.NoError(t, err)
	require.Len(t, inputs, 2)

	rawIn := inputs["urn:supercargo:hub:contract:commerce_lake-internal-orders_raw:v1"]
	auditIn := inputs["urn:supercargo:hub:contract:commerce_lake-internal-audit_events:v1"]
	require.NotNil(t, rawIn)
	require.NotNil(t, auditIn)

	assert.Equal(t, "iceberg", rawIn.StorageFormat)
	assert.Equal(t, "gs://commerce-lake-iceberg/staging/orders_raw", rawIn.StorageURI)
	assert.Equal(t, "projects/proj-lake/locations/europe-west1/connections/biglake-iceberg", rawIn.IcebergConnectionResourceName)
	assert.Equal(t, "europe-west1", rawIn.Location)

	assert.Equal(t, "native", auditIn.StorageFormat)
	assert.Empty(t, auditIn.StorageURI)
	assert.Empty(t, auditIn.ConnectionID)
}

func TestLoadCompiledInputs_LegacySourceRefFallback(t *testing.T) {
	t.Parallel()

	t.Run("uses LoadManifestExtras source_ref when sourceRef absent on legacy lockfile", func(t *testing.T) {
		t.Parallel()
		tempDir := t.TempDir()
		manifestPath := filepath.Join(tempDir, "dataproduct.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`output_ports:
  - name: orders_replica
    source_ref: orders_in
  - name: users_replica
    source_ref: users_in
`), 0644))

		lockDir := filepath.Join(tempDir, ".supercargo", "lock", "shop")
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "views"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "ingress"), 0755))

		// Multi-input legacy lockfile without sourceRef on outputPorts.
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(`id: urn:supercargo:hub:product:shop
input_ports:
  - name: orders_in
    source: managed
  - name: users_in
    source: managed
output_ports:
  - name: orders_replica
    physical:
      bigquery:
        storage_format: iceberg
        connection_id: p1.eu.c1
        storage_uri: gs://shop-lake/orders/
  - name: users_replica
    physical:
      bigquery:
        storage_format: native
`), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "views", "orders_replica.sql"), []byte("SELECT 1;"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "views", "users_replica.sql"), []byte("SELECT 1;"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "ingress", "orders_in.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:shop-internal-orders_in:v1\n  data_asset: orders_in\n"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "ingress", "users_in.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:shop-internal-users_in:v1\n  data_asset: users_in\n"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "shop_internal.orders_in.schema.json"), []byte(`[{"name":"id","type":"STRING"}]`), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "shop_internal.users_in.schema.json"), []byte(`[{"name":"id","type":"STRING"}]`), 0644))

		extras := LoadManifestExtras(manifestPath)
		inputs, err := LoadCompiledInputs(lockDir, "shop", extras)
		require.NoError(t, err)
		require.Len(t, inputs, 2)

		assert.Equal(t, "iceberg", inputs["urn:supercargo:hub:contract:shop-internal-orders_in:v1"].StorageFormat)
		assert.Equal(t, "gs://shop-lake/orders", inputs["urn:supercargo:hub:contract:shop-internal-orders_in:v1"].StorageURI)
		assert.Equal(t, "native", inputs["urn:supercargo:hub:contract:shop-internal-users_in:v1"].StorageFormat)
		assert.Empty(t, inputs["urn:supercargo:hub:contract:shop-internal-users_in:v1"].StorageURI)
	})

	t.Run("ODPS sourceRef takes precedence over LoadManifestExtras when present", func(t *testing.T) {
		t.Parallel()
		tempDir := t.TempDir()
		manifestPath := filepath.Join(tempDir, "dataproduct.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`output_ports:
  - name: orders_replica
    source_ref: users_in
`), 0644))

		lockDir := filepath.Join(tempDir, ".supercargo", "lock", "shop")
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "views"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "ingress"), 0755))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(`id: urn:supercargo:hub:product:shop
inputPorts:
  - name: orders_in
    source: managed
  - name: users_in
    source: managed
outputPorts:
  - name: orders_replica
    sourceRef: orders_in
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://shop-lake/orders
`), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "views", "orders_replica.sql"), []byte("SELECT 1;"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "ingress", "orders_in.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:shop-internal-orders_in:v1\n  data_asset: orders_in\n"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "ingress", "users_in.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:shop-internal-users_in:v1\n  data_asset: users_in\n"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "shop_internal.orders_in.schema.json"), []byte(`[{"name":"id","type":"STRING"}]`), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "shop_internal.users_in.schema.json"), []byte(`[{"name":"id","type":"STRING"}]`), 0644))

		extras := LoadManifestExtras(manifestPath)
		inputs, err := LoadCompiledInputs(lockDir, "shop", extras)
		require.NoError(t, err)
		assert.Equal(t, "iceberg", inputs["urn:supercargo:hub:contract:shop-internal-orders_in:v1"].StorageFormat)
		assert.Equal(t, "native", inputs["urn:supercargo:hub:contract:shop-internal-users_in:v1"].StorageFormat)
	})
}

func TestIcebergValidation_NegativeMatrix(t *testing.T) {
	t.Parallel()

	t.Run("malformed storage_uri and connection_id fail closed with bearer-token redaction", func(t *testing.T) {
		t.Parallel()
		uriVal := "test-uri-001"
		badURIs := []string{
			"",
			"s3://bucket/path",
			"gs://",
			"gs://A",
			"gs://upper-Case-bucket/p",
			"gs://valid-bucket//double",
			"gs://valid-bucket/a/../b",
			"gs://valid-bucket/a?foo=bar",
			"gs://valid-bucket/a#frag",
			"gs://valid-bucket/a;drop",
			"gs://valid-bucket/a--b",
			"gs://valid-bucket/a/*b",
			"gs://valid-bucket/a\x00b",
			"gs://valid-bucket/" + testBearerHeader(uriVal),
		}
		for _, raw := range badURIs {
			_, err := ParseAndNormalizeBigQueryStorageURI(raw)
			require.Error(t, err, "expected error for storage_uri %q", raw)
			assert.Contains(t, err.Error(), "[ERR_INVALID_ARGUMENT]")
			assert.NotContains(t, err.Error(), uriVal)
		}

		connVal := "test-conn-001"
		badConns := []string{
			"",
			"p1.eu",
			"p1.eu.c1.extra",
			"projects/p1/locations/eu",
			"projects//locations/eu/connections/c1",
			"projects/p1/locations/eu/connections/c1;DROP",
			"p1.eu.c1--comment",
			"p1.eu.c1\x7f",
			testBearerHeader(connVal),
		}
		for _, raw := range badConns {
			_, err := ParseAndNormalizeBigQueryConnectionID(raw)
			require.Error(t, err, "expected error for connection_id %q", raw)
			assert.Contains(t, err.Error(), "[ERR_INVALID_ARGUMENT]")
			assert.NotContains(t, err.Error(), connVal)
		}
	})

	cases := []struct {
		name        string
		odpsYAML    string
		wantErrPart string
	}{
		{
			name: "native output with connection_id fails closed",
			odpsYAML: `id: urn:supercargo:hub:product:p
outputPorts:
  - name: out1
    physical:
      bigquery:
        storage_format: native
        connection_id: p1.eu.c1
`,
			wantErrPart: "[ERR_INVALID_ARGUMENT]",
		},
		{
			name: "native input with storage_uri fails closed",
			odpsYAML: `id: urn:supercargo:hub:product:p
inputPorts:
  - name: in1
    physical:
      bigquery:
        storage_uri: gs://iceberg-b1/p
`,
			wantErrPart: "[ERR_INVALID_ARGUMENT]",
		},
		{
			name: "iceberg output missing connection_id fails closed",
			odpsYAML: `id: urn:supercargo:hub:product:p
outputPorts:
  - name: out1
    physical:
      bigquery:
        storageFormat: iceberg
        storageUri: gs://iceberg-b1/p
`,
			wantErrPart: "[ERR_INVALID_ARGUMENT]",
		},
		{
			name: "iceberg output missing storage_uri fails closed",
			odpsYAML: `id: urn:supercargo:hub:product:p
outputPorts:
  - name: out1
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
`,
			wantErrPart: "[ERR_INVALID_ARGUMENT]",
		},
		{
			name: "sibling outputs sharing source_ref with differing storage_format fail closed",
			odpsYAML: `id: urn:supercargo:hub:product:p
inputPorts:
  - name: in1
outputPorts:
  - name: out1
    sourceRef: in1
    materialization: view
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://iceberg-b1/p
  - name: out2
    sourceRef: in1
    materialization: view
`,
			wantErrPart: "inconsistent BigQuery storage settings",
		},
		{
			name: "sibling outputs sharing source_ref with differing storage_uri fail closed",
			odpsYAML: `id: urn:supercargo:hub:product:p
inputPorts:
  - name: in1
outputPorts:
  - name: out1
    sourceRef: in1
    materialization: view
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://iceberg-b1/p1
  - name: out2
    sourceRef: in1
    materialization: view
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://iceberg-b1/p2
`,
			wantErrPart: "inconsistent BigQuery storage settings",
		},
		{
			name: "input iceberg and linked view explicitly native fail closed",
			odpsYAML: `id: urn:supercargo:hub:product:p
inputPorts:
  - name: in1
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://iceberg-b1/p1
outputPorts:
  - name: out1
    sourceRef: in1
    materialization: view
    physical:
      bigquery:
        storageFormat: native
`,
			wantErrPart: "inconsistent BigQuery storage settings",
		},
		{
			name: "duplicate normalized storage_uri across 2 inputs with trailing slash equivalence fails closed",
			odpsYAML: `id: urn:supercargo:hub:product:p
inputPorts:
  - name: in1
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://iceberg-b1/shared/
  - name: in2
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://iceberg-b1/shared
`,
			wantErrPart: "shares storage_uri",
		},
		{
			name: "duplicate normalized storage_uri across 2 direct tables fails closed",
			odpsYAML: `id: urn:supercargo:hub:product:p
outputPorts:
  - name: out1
    materialization: table
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://iceberg-b1/shared/
  - name: out2
    materialization: table
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://iceberg-b1/shared
`,
			wantErrPart: "shares storage_uri",
		},
		{
			name: "duplicate normalized storage_uri across staging input and direct table fails closed",
			odpsYAML: `id: urn:supercargo:hub:product:p
inputPorts:
  - name: in1
outputPorts:
  - name: out_view
    sourceRef: in1
    materialization: view
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://iceberg-b1/shared/
  - name: out_direct
    materialization: table
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://iceberg-b1/shared
`,
			wantErrPart: "shares storage_uri",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			lockDir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(tc.odpsYAML), 0644))

			_, err := LoadCompiledOutputs(lockDir, "p")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "[ERR_INVALID_ARGUMENT]")
			assert.Contains(t, err.Error(), tc.wantErrPart)

			_, errIn := LoadCompiledInputs(lockDir, "p")
			require.Error(t, errIn)
			assert.Contains(t, errIn.Error(), "[ERR_INVALID_ARGUMENT]")
		})
	}
}

func TestLoadCompiled_SymlinkContainmentAndScrubbing(t *testing.T) {
	t.Parallel()

	t.Run("symlinked dataproduct.odps.yaml escaping lockDir fails closed and scrubs bearer token", func(t *testing.T) {
		t.Parallel()
		rootDir := t.TempDir()
		outsideVal := "outside-odps-val"
		lockVal := "lock-val-001"
		outsideFile := filepath.Join(rootDir, "ref-"+testBearerHeader(outsideVal)+".yaml")
		require.NoError(t, os.WriteFile(outsideFile, []byte("id: urn:supercargo:hub:product:p\n"), 0644))

		lockDir := filepath.Join(rootDir, "lock-"+testBearerHeader(lockVal))
		require.NoError(t, os.MkdirAll(lockDir, 0755))
		require.NoError(t, os.Symlink(outsideFile, filepath.Join(lockDir, "dataproduct.odps.yaml")))

		_, err := LoadCompiledOutputs(lockDir, "p")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "[E_LOCKFILE_PATH_TRAVERSAL]")
		assert.Contains(t, err.Error(), "Bearer [REDACTED]")
		assert.NotContains(t, err.Error(), lockVal)

		_, errLoc := LoadCompiledLocation(lockDir)
		require.Error(t, errLoc)
		assert.Contains(t, errLoc.Error(), "[E_LOCKFILE_PATH_TRAVERSAL]")
	})

	t.Run("symlinked direct table schema escaping lockDir fails closed", func(t *testing.T) {
		t.Parallel()
		rootDir := t.TempDir()
		outsideSchema := filepath.Join(rootDir, "outside.schema.json")
		require.NoError(t, os.WriteFile(outsideSchema, []byte(`[{"name":"id","type":"STRING"}]`), 0644))

		lockDir := filepath.Join(rootDir, "lock")
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(`id: urn:supercargo:hub:product:p
outputPorts:
  - name: direct_tbl
    materialization: table
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: p1.eu.c1
        storageUri: gs://iceberg-b1/direct
`), 0644))
		require.NoError(t, os.Symlink(outsideSchema, filepath.Join(lockDir, "schemas", "direct_tbl.schema.json")))

		_, err := LoadCompiledOutputs(lockDir, "p")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "[E_LOCKFILE_PATH_TRAVERSAL]")
	})
}
