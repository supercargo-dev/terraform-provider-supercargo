package manifest

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	hubv1 "github.com/supercargo-dev/core/gen/go/hub/v1"
	"github.com/supercargo-dev/core/pkg/validation"
	"google.golang.org/protobuf/encoding/protojson"
	"gopkg.in/yaml.v3"
)

// ErrMissingContractAndSchema indicates neither a contract file with schema fields nor a schema JSON file was found for a port.
var ErrMissingContractAndSchema = errors.New("missing contract file and schema JSON")

// IngestionEngine identifies how an asset is materialized into BigQuery.
type IngestionEngine string

const (
	// IngestionEngineUnspecified defaults to standard streaming behavior (or manifest/port inference).
	IngestionEngineUnspecified IngestionEngine = ""
	// IngestionEngineStreaming materializes repeated fields as BigQuery REPEATED arrays.
	IngestionEngineStreaming IngestionEngine = "streaming"
	// IngestionEngineDLT materializes repeated fields as JSON NULLABLE (dlt max_table_nesting=0).
	IngestionEngineDLT IngestionEngine = "dlt"
)

// SchemaOptions configures BigQuery schema translation options.
type SchemaOptions struct {
	IngestionEngine    IngestionEngine
	IncludeDLTMetadata bool
	IncludeGSheetCDC   bool
}

// IsGoogleSheetsDLTSource reports whether source targets the dlt://google_sheets connector.
func IsGoogleSheetsDLTSource(source string) bool {
	src := strings.ToLower(strings.TrimSpace(source))
	const prefix = "dlt://google_sheets"
	return src == prefix || strings.HasPrefix(src, prefix+"/") || strings.HasPrefix(src, prefix+"?")
}

// ExtractProductSlugFromURN extracts the product slug from a product URN,
// handling both versioned (urn:supercargo:hub:product:<slug>:v1) and unversioned URNs.
func ExtractProductSlugFromURN(urn string) string {
	trimmed := strings.TrimSpace(urn)
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, ":")
	if len(parts) == 1 {
		return trimmed
	}
	last := strings.TrimSpace(parts[len(parts)-1])
	if len(parts) >= 3 && isVersionSegment(last) {
		return strings.TrimSpace(parts[len(parts)-2])
	}
	return last
}

func isVersionSegment(s string) bool {
	if len(s) < 2 || (s[0] != 'v' && s[0] != 'V') {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ManifestExtras carries optional YAML-only port lineage fields (output_ports[].source_ref and transforms)
// that may not be present on older pinned hub/v1 protobuf structs.
type ManifestExtras struct {
	OutputSourceRefs map[string]string
	TransformNames   map[string]bool
	TransformTargets map[string]bool
}

var bearerTokenRegex = regexp.MustCompile(`(?i)\bbearer\s+[^\s"',;]+`)

// ScrubBearerTokens redacts bearer credentials and secret KV/private-key material in diagnostic and error strings.
func ScrubBearerTokens(msg string) string {
	scrubbed := validation.ScrubFinOpsError(msg)
	return bearerTokenRegex.ReplaceAllString(scrubbed, "Bearer [REDACTED]")
}

// ParseIngestionEngine parses and validates a BigQuery ingestion engine identifier,
// scrubbing any bearer tokens on error paths.
func ParseIngestionEngine(raw string) (IngestionEngine, error) {
	trimmed := strings.TrimSpace(raw)
	switch strings.ToLower(trimmed) {
	case "", "unspecified":
		return IngestionEngineUnspecified, nil
	case "streaming":
		return IngestionEngineStreaming, nil
	case "dlt":
		return IngestionEngineDLT, nil
	default:
		return "", fmt.Errorf("unsupported ingestion engine %q: must be \"streaming\" or \"dlt\"", ScrubBearerTokens(trimmed))
	}
}

// InferIngestionEngine infers the IngestionEngine from an input port source URI and type.
func InferIngestionEngine(source, portType string) IngestionEngine {
	src := strings.ToLower(strings.TrimSpace(source))
	pt := strings.ToLower(strings.TrimSpace(portType))
	if pt == "dlt" || src == "dlt" || strings.HasPrefix(src, "dlt://") {
		return IngestionEngineDLT
	}
	return IngestionEngineStreaming
}

func parseEngineFromLabels(labels map[string]string) (IngestionEngine, bool, error) {
	if len(labels) == 0 {
		return IngestionEngineUnspecified, false, nil
	}
	for _, k := range []string{"supercargo.ingestion_engine", "ingestion_engine"} {
		if raw, ok := labels[k]; ok && strings.TrimSpace(raw) != "" {
			parsed, err := ParseIngestionEngine(raw)
			if err != nil {
				return "", false, err
			}
			if parsed == IngestionEngineUnspecified {
				return IngestionEngineStreaming, true, nil
			}
			return parsed, true, nil
		}
	}
	return IngestionEngineUnspecified, false, nil
}

// LoadManifestExtras parses optional YAML-only source_ref and transforms fields from a dataproduct.yaml file.
func LoadManifestExtras(manifestPath string) ManifestExtras {
	var extras ManifestExtras
	if strings.TrimSpace(manifestPath) == "" {
		return extras
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return extras
	}
	var raw struct {
		OutputPorts []struct {
			Name         string `yaml:"name"`
			SourceRef    string `yaml:"source_ref"`
			SourceRefCam string `yaml:"sourceRef"`
		} `yaml:"output_ports"`
		OutputPortsCam []struct {
			Name         string `yaml:"name"`
			SourceRef    string `yaml:"source_ref"`
			SourceRefCam string `yaml:"sourceRef"`
		} `yaml:"outputPorts"`
		Outputs []struct {
			Name         string `yaml:"name"`
			SourceRef    string `yaml:"source_ref"`
			SourceRefCam string `yaml:"sourceRef"`
		} `yaml:"outputs"`
		Transforms []struct {
			Name          string   `yaml:"name"`
			TargetOutputs []string `yaml:"target_outputs"`
		} `yaml:"transforms"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return extras
	}
	outPorts := raw.OutputPorts
	if len(outPorts) == 0 && len(raw.OutputPortsCam) > 0 {
		outPorts = raw.OutputPortsCam
	}
	if len(outPorts) == 0 && len(raw.Outputs) > 0 {
		outPorts = raw.Outputs
	}
	if len(outPorts) > 0 {
		extras.OutputSourceRefs = make(map[string]string, len(outPorts))
		for _, op := range outPorts {
			srcRef := strings.TrimSpace(op.SourceRefCam)
			if srcRef == "" {
				srcRef = strings.TrimSpace(op.SourceRef)
			}
			if op.Name != "" && srcRef != "" {
				extras.OutputSourceRefs[op.Name] = srcRef
			}
		}
	}
	if len(raw.Transforms) > 0 {
		extras.TransformNames = make(map[string]bool, len(raw.Transforms))
		extras.TransformTargets = make(map[string]bool, len(raw.Transforms))
		for _, tr := range raw.Transforms {
			if tr.Name != "" {
				extras.TransformNames[tr.Name] = true
			}
			for _, target := range tr.TargetOutputs {
				if target != "" {
					extras.TransformTargets[target] = true
				}
			}
		}
	}
	return extras
}

// ResolvePortSchemaOptions resolves per-port BigQuery SchemaOptions from explicit overrides,
// contract/manifest labels, output port evolution_profile, source_ref / contract URN links,
// and DLT input ports while enforcing Transform Isolation.
func ResolvePortSchemaOptions(
	manifest *hubv1.ProductManifest,
	outputPort *hubv1.OutputPort,
	inputPort *hubv1.InputPort,
	contractLabels map[string]string,
	contractURN string,
	explicit SchemaOptions,
	extras ...ManifestExtras,
) (SchemaOptions, error) {
	parsedExplicit, err := ParseIngestionEngine(string(explicit.IngestionEngine))
	if err != nil {
		return SchemaOptions{}, err
	}
	resolved := SchemaOptions{
		IncludeDLTMetadata: explicit.IncludeDLTMetadata,
		IncludeGSheetCDC:   explicit.IncludeGSheetCDC,
	}

	isGSheetPort := func() bool {
		if inputPort != nil && IsGoogleSheetsDLTSource(inputPort.Source) {
			return true
		}
		if manifest != nil && contractURN != "" {
			for _, in := range manifest.InputPorts {
				if in == nil || !IsGoogleSheetsDLTSource(in.Source) {
					continue
				}
				inURN := in.ContractUrn
				if in.Contract != nil && in.Contract.Urn != "" {
					inURN = in.Contract.Urn
				}
				if (inURN != "" && inURN == contractURN) || (in.Name != "" && strings.Contains(contractURN, "-internal-"+in.Name)) {
					return true
				}
			}
		}
		if outputPort != nil && manifest != nil && outputPort.Contract != nil && outputPort.Contract.Urn != "" {
			for _, in := range manifest.InputPorts {
				if in == nil || !IsGoogleSheetsDLTSource(in.Source) {
					continue
				}
				inURN := in.ContractUrn
				if in.Contract != nil && in.Contract.Urn != "" {
					inURN = in.Contract.Urn
				}
				if inURN != "" && inURN == outputPort.Contract.Urn {
					return true
				}
			}
		}
		return false
	}

	if parsedExplicit != IngestionEngineUnspecified {
		resolved.IngestionEngine = parsedExplicit
		if isGSheetPort() {
			resolved.IncludeGSheetCDC = true
			resolved.IncludeDLTMetadata = true
		}
		return resolved, nil
	}

	if eng, ok, err := parseEngineFromLabels(contractLabels); err != nil {
		return SchemaOptions{}, err
	} else if ok {
		resolved.IngestionEngine = eng
		if isGSheetPort() {
			resolved.IncludeGSheetCDC = true
			resolved.IncludeDLTMetadata = true
		}
		return resolved, nil
	}

	var manifestEngine IngestionEngine
	var hasManifestLabel bool
	if manifest != nil && manifest.Meta != nil {
		manifestEngine, hasManifestLabel, err = parseEngineFromLabels(manifest.Meta.Labels)
		if err != nil {
			return SchemaOptions{}, err
		}
	}

	var ext ManifestExtras
	if len(extras) > 0 {
		ext = extras[0]
	}

	resolveForOutput := func(port *hubv1.OutputPort) IngestionEngine {
		prof := strings.ToUpper(strings.TrimSpace(port.EvolutionProfile))
		if prof == "BIGQUERY_DLT" || prof == "DLT" {
			return IngestionEngineDLT
		}
		sourceRef := ext.OutputSourceRefs[port.Name]
		isTransformBacked := ext.TransformTargets[port.Name] || (sourceRef != "" && ext.TransformNames[sourceRef])
		if isTransformBacked {
			if hasManifestLabel {
				return manifestEngine
			}
			return IngestionEngineStreaming
		}
		if manifest != nil {
			if sourceRef != "" {
				for _, in := range manifest.InputPorts {
					if in != nil && in.Name == sourceRef {
						if InferIngestionEngine(in.Source, in.Type) == IngestionEngineDLT {
							return IngestionEngineDLT
						}
					}
				}
			} else if port.Contract != nil && port.Contract.Urn != "" {
				for _, in := range manifest.InputPorts {
					if in == nil {
						continue
					}
					inURN := in.ContractUrn
					if in.Contract != nil && in.Contract.Urn != "" {
						inURN = in.Contract.Urn
					}
					if inURN == port.Contract.Urn && InferIngestionEngine(in.Source, in.Type) == IngestionEngineDLT {
						return IngestionEngineDLT
					}
				}
			}
			if sourceRef == "" && len(manifest.InputPorts) == 1 && manifest.InputPorts[0] != nil {
				if InferIngestionEngine(manifest.InputPorts[0].Source, manifest.InputPorts[0].Type) == IngestionEngineDLT {
					return IngestionEngineDLT
				}
			}
		}
		if hasManifestLabel {
			return manifestEngine
		}
		return IngestionEngineStreaming
	}

	if outputPort != nil {
		resolved.IngestionEngine = resolveForOutput(outputPort)
		if isGSheetPort() {
			resolved.IncludeGSheetCDC = true
			resolved.IncludeDLTMetadata = true
		}
		return resolved, nil
	}

	if inputPort != nil {
		if IsGoogleSheetsDLTSource(inputPort.Source) {
			resolved.IngestionEngine = IngestionEngineDLT
			resolved.IncludeGSheetCDC = true
			resolved.IncludeDLTMetadata = true
			return resolved, nil
		}
		if InferIngestionEngine(inputPort.Source, inputPort.Type) == IngestionEngineDLT {
			resolved.IngestionEngine = IngestionEngineDLT
			return resolved, nil
		}
		if hasManifestLabel {
			resolved.IngestionEngine = manifestEngine
			return resolved, nil
		}
		resolved.IngestionEngine = IngestionEngineStreaming
		return resolved, nil
	}

	if manifest != nil && contractURN != "" {
		for _, op := range manifest.OutputPorts {
			if op != nil && op.Contract != nil && op.Contract.Urn == contractURN {
				resolved.IngestionEngine = resolveForOutput(op)
				if isGSheetPort() {
					resolved.IncludeGSheetCDC = true
					resolved.IncludeDLTMetadata = true
				}
				return resolved, nil
			}
		}
		for _, in := range manifest.InputPorts {
			if in == nil {
				continue
			}
			inURN := in.ContractUrn
			if in.Contract != nil && in.Contract.Urn != "" {
				inURN = in.Contract.Urn
			}
			if (inURN != "" && inURN == contractURN) || (in.Name != "" && strings.Contains(contractURN, "-internal-"+in.Name)) {
				if IsGoogleSheetsDLTSource(in.Source) {
					resolved.IngestionEngine = IngestionEngineDLT
					resolved.IncludeGSheetCDC = true
					resolved.IncludeDLTMetadata = true
					return resolved, nil
				}
				if InferIngestionEngine(in.Source, in.Type) == IngestionEngineDLT {
					resolved.IngestionEngine = IngestionEngineDLT
					return resolved, nil
				}
			}
		}
	}

	if isGSheetPort() {
		resolved.IngestionEngine = IngestionEngineDLT
		resolved.IncludeGSheetCDC = true
		resolved.IncludeDLTMetadata = true
		return resolved, nil
	}

	if hasManifestLabel {
		resolved.IngestionEngine = manifestEngine
		return resolved, nil
	}
	resolved.IngestionEngine = IngestionEngineStreaming
	return resolved, nil
}

// ResolvedContract represents a data contract resolved from a product manifest and local filesystem.
type ResolvedContract struct {
	URN          string `json:"urn"`
	Version      string `json:"version"`
	Name         string `json:"name"`
	ContractPath string `json:"contract_path"`
	SchemaPath   string `json:"schema_path"`
	SchemaJSON   string `json:"schema_json"`
	ContentHash  string `json:"content_hash"`
	CommitSha    string `json:"commit_sha"`
	DataAsset    string `json:"data_asset"`
}

type rawContract struct {
	Meta struct {
		URN       string            `yaml:"urn" json:"urn"`
		ID        string            `yaml:"id" json:"id"`
		Version   string            `yaml:"version" json:"version"`
		DataAsset string            `yaml:"data_asset" json:"data_asset"`
		CommitSha string            `yaml:"commit_sha" json:"commit_sha"`
		OwnerTeam string            `yaml:"owner_team" json:"owner_team"`
		Labels    map[string]string `yaml:"labels" json:"labels"`
	} `yaml:"meta" json:"meta"`
	Schema []rawContractField `yaml:"schema" json:"schema"`
}

type rawContractField struct {
	Name        string             `yaml:"name" json:"name"`
	Type        string             `yaml:"type" json:"type"`
	Mode        string             `yaml:"mode" json:"mode"`
	Description string             `yaml:"description" json:"description"`
	Fields      []rawContractField `yaml:"fields" json:"fields"`
}

type rawRecordSpec struct {
	Name   string `yaml:"name"`
	Fields map[string]struct {
		Type        string `yaml:"type"`
		Required    bool   `yaml:"required"`
		PrimaryKey  bool   `yaml:"primary_key"`
		Description string `yaml:"description"`
	} `yaml:"fields"`
}

func parseRecordSpecFields(data []byte) ([]rawContractField, string, error) {
	var rec rawRecordSpec
	if err := yaml.Unmarshal(data, &rec); err != nil {
		return nil, "", err
	}
	names := make([]string, 0, len(rec.Fields))
	for name := range rec.Fields {
		names = append(names, name)
	}
	sort.Strings(names)

	fields := make([]rawContractField, 0, len(names))
	for _, name := range names {
		f := rec.Fields[name]
		upperType := strings.ToUpper(strings.TrimSpace(f.Type))
		mode := "NULLABLE"
		if strings.HasPrefix(upperType, "LIST<") || strings.HasPrefix(upperType, "ARRAY<") || strings.HasPrefix(upperType, "[]") || upperType == "LIST" || upperType == "ARRAY" {
			mode = "REPEATED"
		} else if f.Required || f.PrimaryKey {
			mode = "REQUIRED"
		}
		fields = append(fields, rawContractField{
			Name:        name,
			Type:        f.Type,
			Mode:        mode,
			Description: f.Description,
		})
	}
	return fields, rec.Name, nil
}

// BQFieldJSON represents a field in a BigQuery JSON schema.
type BQFieldJSON struct {
	Name        string        `json:"name"`
	Type        string        `json:"type"`
	Mode        string        `json:"mode,omitempty"`
	Description string        `json:"description,omitempty"`
	Fields      []BQFieldJSON `json:"fields,omitempty"`
}

// ParseSLATier parses flexible SLA tier names into hubv1.SLATier enum.
func ParseSLATier(tierStr string) (hubv1.SLATier, bool) {
	s := strings.ToUpper(strings.TrimSpace(tierStr))
	if val, ok := hubv1.SLATier_value[s]; ok {
		return hubv1.SLATier(val), true
	}
	if val, ok := hubv1.SLATier_value["SLA_TIER_"+s]; ok {
		return hubv1.SLATier(val), true
	}

	switch s {
	case "GOLD", "TIER_1", "TIER-1", "TIER1", "1", "MISSION_CRITICAL", "MISSION-CRITICAL":
		return hubv1.SLATier_SLA_TIER_1_MISSION_CRITICAL, true
	case "SILVER", "TIER_2", "TIER-2", "TIER2", "2", "IMPORTANT":
		return hubv1.SLATier_SLA_TIER_2_IMPORTANT, true
	case "BRONZE", "TIER_3", "TIER-3", "TIER3", "3", "BEST_EFFORT", "BEST-EFFORT":
		return hubv1.SLATier_SLA_TIER_3_BEST_EFFORT, true
	case "TIER_4", "TIER-4", "TIER4", "4", "NON_CRITICAL", "NON-CRITICAL":
		return hubv1.SLATier_SLA_TIER_4_NON_CRITICAL, true
	case "UNSPECIFIED", "0":
		return hubv1.SLATier_SLA_TIER_UNSPECIFIED, true
	default:
		return hubv1.SLATier_SLA_TIER_UNSPECIFIED, false
	}
}

func normalizeArchetypeEnumString(raw string) (string, bool) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "PRODUCT_ARCHETYPE_SOURCE_ALIGNED", "SOURCE_ALIGNED", "SADP", "SOURCE":
		return hubv1.ProductArchetype_PRODUCT_ARCHETYPE_SOURCE_ALIGNED.String(), true
	case "PRODUCT_ARCHETYPE_INTERMEDIATE", "INTERMEDIATE", "IDP", "AGGREGATE":
		return hubv1.ProductArchetype_PRODUCT_ARCHETYPE_INTERMEDIATE.String(), true
	case "PRODUCT_ARCHETYPE_CONSUMER_ALIGNED", "CONSUMER_ALIGNED", "CADP", "CONSUMER":
		return hubv1.ProductArchetype_PRODUCT_ARCHETYPE_CONSUMER_ALIGNED.String(), true
	case "PRODUCT_ARCHETYPE_UNSPECIFIED", "UNSPECIFIED":
		return hubv1.ProductArchetype_PRODUCT_ARCHETYPE_UNSPECIFIED.String(), true
	default:
		return "", false
	}
}

// Load reads a YAML manifest file and unmarshals it into a protobuf message.
func Load(path string) (*hubv1.ProductManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read manifest file: %w", err)
	}

	// 1. Unmarshal YAML to generic map
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("failed to unmarshal YAML: %w", err)
	}

	normalizeAuthoringProductManifest(path, raw)

	// Prefer meta.archetype over top-level archetype and normalize shorthand forms (e.g. sadp/idp/cadp)
	// so protojson.Unmarshal populates ProductMeta.Archetype cleanly.
	topArchetype := stringFromAny(raw["archetype"])
	if metaRaw, ok := raw["meta"].(map[string]any); ok && metaRaw != nil {
		archCandidate := stringFromAny(metaRaw["archetype"])
		if archCandidate == "" {
			archCandidate = topArchetype
		}
		if archCandidate != "" {
			if normArch, ok := normalizeArchetypeEnumString(archCandidate); ok {
				metaRaw["archetype"] = normArch
			}
		}
	} else if topArchetype != "" {
		if normArch, ok := normalizeArchetypeEnumString(topArchetype); ok {
			raw["meta"] = map[string]any{"archetype": normArch}
		}
	}

	if slaRaw, ok := raw["sla"].(map[string]any); ok {
		if tierVal, ok := slaRaw["tier"].(string); ok && tierVal != "" {
			parsedTier, ok := ParseSLATier(tierVal)
			if !ok {
				return nil, fmt.Errorf("invalid SLA tier: '%s' is not a valid SLA tier. Valid values include: SLA_TIER_1_MISSION_CRITICAL (GOLD, TIER_1, MISSION_CRITICAL), SLA_TIER_2_IMPORTANT (SILVER, TIER_2, IMPORTANT), SLA_TIER_3_BEST_EFFORT (BRONZE, TIER_3, BEST_EFFORT)", ScrubBearerTokens(tierVal))
			}
			slaRaw["tier"] = parsedTier.String()
		}
	}

	// 2. Marshal to JSON
	jsonBytes, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("failed to convert YAML to JSON: %w", err)
	}

	// 3. Unmarshal JSON to Proto
	manifest := &hubv1.ProductManifest{}
	unmarshaler := protojson.UnmarshalOptions{
		DiscardUnknown: true, // Allow for fields in YAML that aren't in Proto yet
	}
	if err := unmarshaler.Unmarshal(jsonBytes, manifest); err != nil {
		return nil, fmt.Errorf("failed to unmarshal JSON to Proto: %s", ScrubBearerTokens(err.Error()))
	}

	return manifest, nil
}

func stringFromAny(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func cloneAnyMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func normalizeLensEnumString(raw string) string {
	norm := strings.ToUpper(strings.TrimSpace(raw))
	if norm == "" {
		return ""
	}
	if _, ok := hubv1.LensType_value[norm]; ok {
		return norm
	}
	prefixed := "LENS_TYPE_" + strings.ReplaceAll(norm, "-", "_")
	if _, ok := hubv1.LensType_value[prefixed]; ok {
		return prefixed
	}
	return ""
}

func normalizeSlugCandidate(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	lastDash := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func deriveAuthoringProductSlug(path string, raw, metaMap map[string]any, existingURN string) string {
	if slug := stringFromAny(raw["slug"]); slug != "" {
		return slug
	}
	if existingURN != "" {
		if slug := ExtractProductSlugFromURN(existingURN); slug != "" {
			return slug
		}
	}
	base := strings.ToLower(filepath.Base(path))
	for _, suffix := range []string{".product.sc.yaml", ".product.sc.yml"} {
		if strings.HasSuffix(base, suffix) {
			if trimmed := strings.TrimSuffix(filepath.Base(path), suffix); trimmed != "" {
				return trimmed
			}
		}
	}
	if name := stringFromAny(metaMap["name"]); name != "" {
		return normalizeSlugCandidate(name)
	}
	if name := stringFromAny(raw["name"]); name != "" {
		return normalizeSlugCandidate(name)
	}
	return ""
}

func normalizeAuthoringProductManifest(path string, raw map[string]any) {
	if raw == nil {
		return
	}
	inputPortsSlice, _ := raw["input_ports"].([]any)
	outputPortsSlice, _ := raw["output_ports"].([]any)
	inputsRaw, hasInputs := raw["inputs"]
	outputsRaw, hasOutputs := raw["outputs"]
	isProductSC := strings.HasSuffix(strings.ToLower(path), ".product.sc.yaml") ||
		strings.HasSuffix(strings.ToLower(path), ".product.sc.yml") ||
		strings.EqualFold(stringFromAny(raw["kind"]), "DataProduct")

	if len(inputPortsSlice) > 0 || (!hasInputs && !hasOutputs && !isProductSC) {
		return
	}

	metaMap, _ := raw["meta"].(map[string]any)
	if metaMap == nil {
		metaMap = make(map[string]any)
	} else {
		metaMap = cloneAnyMap(metaMap)
	}

	urn := stringFromAny(metaMap["urn"])
	if urn == "" {
		urn = stringFromAny(raw["urn"])
	}

	productSlug := deriveAuthoringProductSlug(path, raw, metaMap, urn)
	if urn == "" && productSlug != "" {
		urn = fmt.Sprintf("urn:supercargo:hub:product:%s:v1", productSlug)
	}
	if urn != "" {
		metaMap["urn"] = urn
	}
	if stringFromAny(metaMap["name"]) == "" {
		if n := stringFromAny(raw["name"]); n != "" {
			metaMap["name"] = n
		}
	}
	if stringFromAny(metaMap["version"]) == "" {
		if v := stringFromAny(raw["version"]); v != "" {
			metaMap["version"] = v
		}
	}
	if metaMap["owner"] == nil && raw["owner"] != nil {
		metaMap["owner"] = raw["owner"]
	}
	raw["meta"] = metaMap

	if hasInputs && len(inputPortsSlice) == 0 {
		if inputsList, ok := inputsRaw.([]any); ok && len(inputsList) > 0 {
			translated := make([]any, 0, len(inputsList))
			for _, item := range inputsList {
				m, ok := item.(map[string]any)
				if !ok || m == nil {
					continue
				}
				port := cloneAnyMap(m)
				portName := stringFromAny(port["name"])
				contractURN := stringFromAny(port["contract_urn"])
				contractVersion := stringFromAny(port["contract_version"])
				recordRef := stringFromAny(port["record_ref"])

				if contractMap, ok := port["contract"].(map[string]any); ok && contractMap != nil {
					cm := cloneAnyMap(contractMap)
					if stringFromAny(cm["urn"]) == "" && contractURN != "" {
						cm["urn"] = contractURN
					} else if contractURN == "" && stringFromAny(cm["urn"]) != "" {
						contractURN = stringFromAny(cm["urn"])
					}
					if stringFromAny(cm["version"]) == "" && contractVersion != "" {
						cm["version"] = contractVersion
					}
					port["contract"] = cm
					if stringFromAny(port["contract_urn"]) == "" && contractURN != "" {
						port["contract_urn"] = contractURN
					}
				} else {
					if contractURN == "" && recordRef != "" && productSlug != "" && portName != "" {
						contractURN = fmt.Sprintf("urn:supercargo:hub:contract:%s-internal-%s:v1", productSlug, portName)
					}
					if contractURN != "" || recordRef != "" {
						cm := map[string]any{}
						if contractURN != "" {
							cm["urn"] = contractURN
							port["contract_urn"] = contractURN
						}
						if contractVersion != "" {
							cm["version"] = contractVersion
						}
						port["contract"] = cm
					}
				}

				switch pk := port["primary_key"].(type) {
				case []any:
					parts := make([]string, 0, len(pk))
					for _, elem := range pk {
						if s := stringFromAny(elem); s != "" {
							parts = append(parts, s)
						}
					}
					port["primary_key"] = strings.Join(parts, ",")
				case []string:
					parts := make([]string, 0, len(pk))
					for _, elem := range pk {
						if s := strings.TrimSpace(elem); s != "" {
							parts = append(parts, s)
						}
					}
					port["primary_key"] = strings.Join(parts, ",")
				}

				translated = append(translated, port)
			}
			raw["input_ports"] = translated
		}
	}

	if hasOutputs && len(outputPortsSlice) == 0 {
		if outputsList, ok := outputsRaw.([]any); ok && len(outputsList) > 0 {
			translated := make([]any, 0, len(outputsList))
			for _, item := range outputsList {
				m, ok := item.(map[string]any)
				if !ok || m == nil {
					continue
				}
				port := cloneAnyMap(m)
				portName := stringFromAny(port["name"])
				contractURN := stringFromAny(port["contract_urn"])
				contractVersion := stringFromAny(port["contract_version"])

				if contractMap, ok := port["contract"].(map[string]any); ok && contractMap != nil {
					cm := cloneAnyMap(contractMap)
					if stringFromAny(cm["urn"]) == "" && contractURN != "" {
						cm["urn"] = contractURN
					}
					if stringFromAny(cm["version"]) == "" && contractVersion != "" {
						cm["version"] = contractVersion
					}
					port["contract"] = cm
				} else {
					if contractURN == "" && productSlug != "" && portName != "" {
						contractURN = fmt.Sprintf("urn:supercargo:hub:contract:%s-%s:v1", productSlug, portName)
					}
					if contractURN != "" || contractVersion != "" {
						cm := map[string]any{}
						if contractURN != "" {
							cm["urn"] = contractURN
						}
						if contractVersion != "" {
							cm["version"] = contractVersion
						}
						port["contract"] = cm
					}
				}

				if lensRaw := stringFromAny(port["lens"]); lensRaw != "" {
					if normLens := normalizeLensEnumString(lensRaw); normLens != "" {
						port["lens"] = normLens
					} else {
						delete(port, "lens")
					}
				}

				if pkStr, ok := port["primary_key"].(string); ok {
					trimmed := strings.TrimSpace(pkStr)
					if trimmed == "" {
						delete(port, "primary_key")
					} else {
						rawParts := strings.Split(trimmed, ",")
						parts := make([]string, 0, len(rawParts))
						for _, p := range rawParts {
							if tp := strings.TrimSpace(p); tp != "" {
								parts = append(parts, tp)
							}
						}
						port["primary_key"] = parts
					}
				}

				translated = append(translated, port)
			}
			raw["output_ports"] = translated
		}
	}
}

// ResolveContracts resolves contract YAML files and BigQuery schema JSON files for all input and output ports in a product manifest.
func ResolveContracts(manifestPath string, manifest *hubv1.ProductManifest) (map[string]*ResolvedContract, error) {
	return ResolveContractsWithOptions(manifestPath, manifest, SchemaOptions{})
}

// ResolveContractsWithOptions resolves contract YAML files and BigQuery schema JSON files
// for all input and output ports in a product manifest while applying DLT/streaming SchemaOptions.
func ResolveContractsWithOptions(manifestPath string, manifest *hubv1.ProductManifest, explicitOpts SchemaOptions) (map[string]*ResolvedContract, error) {
	parsedExplicit, err := ParseIngestionEngine(string(explicitOpts.IngestionEngine))
	if err != nil {
		return nil, err
	}
	explicitOpts.IngestionEngine = parsedExplicit

	if explicitOpts.IngestionEngine == IngestionEngineUnspecified && manifest != nil && manifest.Meta != nil {
		if _, _, err := parseEngineFromLabels(manifest.Meta.Labels); err != nil {
			return nil, err
		}
	}

	if manifest == nil || (len(manifest.OutputPorts) == 0 && len(manifest.InputPorts) == 0) {
		return make(map[string]*ResolvedContract), nil
	}

	manifestClean := filepath.Clean(manifestPath)
	manifestDir := filepath.Dir(manifestClean)
	extras := LoadManifestExtras(manifestPath)
	totalPorts := len(manifest.OutputPorts) + len(manifest.InputPorts)
	resolved := make(map[string]*ResolvedContract, totalPorts)

	type portRef struct {
		name       string
		contract   *hubv1.ContractPointer
		outputPort *hubv1.OutputPort
		inputPort  *hubv1.InputPort
	}
	ports := make([]portRef, 0, totalPorts)
	for _, port := range manifest.OutputPorts {
		if port != nil && port.Contract != nil {
			ports = append(ports, portRef{name: port.Name, contract: port.Contract, outputPort: port})
		}
	}
	for _, port := range manifest.InputPorts {
		if port != nil && port.Contract != nil {
			ports = append(ports, portRef{name: port.Name, contract: port.Contract, inputPort: port})
		}
	}

	for _, port := range ports {
		portName := port.name
		contractURN := port.contract.Urn
		contractVersion := port.contract.Version
		explicitPath := port.contract.Path

		mapKey := contractURN
		if mapKey == "" {
			mapKey = portName
		}
		if _, exists := resolved[mapKey]; exists {
			continue
		}

		baseNames := candidateBaseNames(portName, contractURN)
		versions := candidateVersions(contractVersion)

		// 1. Discover Contract YAML
		contractPath, err := discoverContractFile(manifestDir, explicitPath, baseNames, versions)
		if err != nil {
			return nil, fmt.Errorf("failed looking for contract file for port %q: %w", portName, err)
		}

		var rawCont rawContract
		var contentHash string
		var dataAsset string
		var commitSha string

		if contractPath != "" {
			data, err := os.ReadFile(contractPath)
			if err != nil {
				return nil, fmt.Errorf("failed reading contract file %q: %w", contractPath, err)
			}
			h := sha256.Sum256(data)
			contentHash = fmt.Sprintf("%x", h)

			if err := yaml.Unmarshal(data, &rawCont); err != nil {
				return nil, fmt.Errorf("failed parsing contract YAML %q: %w", contractPath, err)
			}

			if rawCont.Meta.URN != "" {
				if contractURN == "" {
					contractURN = rawCont.Meta.URN
				}
			} else if rawCont.Meta.ID != "" {
				if contractURN == "" {
					contractURN = rawCont.Meta.ID
				}
			}
			if rawCont.Meta.Version != "" && contractVersion == "" {
				contractVersion = rawCont.Meta.Version
			}
			dataAsset = rawCont.Meta.DataAsset
			commitSha = rawCont.Meta.CommitSha
		} else if port.inputPort != nil && strings.TrimSpace(port.inputPort.RecordRef) != "" {
			recTarget := strings.TrimSpace(port.inputPort.RecordRef)
			if !filepath.IsAbs(recTarget) {
				recTarget = filepath.Join(manifestDir, recTarget)
			}
			recTarget = filepath.Clean(recTarget)
			if fi, statErr := os.Stat(recTarget); statErr == nil && !fi.IsDir() {
				recData, readErr := os.ReadFile(recTarget)
				if readErr != nil {
					return nil, fmt.Errorf("failed reading record file %q: %w", recTarget, readErr)
				}
				h := sha256.Sum256(recData)
				contentHash = fmt.Sprintf("%x", h)

				recFields, recName, parseErr := parseRecordSpecFields(recData)
				if parseErr != nil {
					return nil, fmt.Errorf("failed parsing record YAML %q: %w", recTarget, parseErr)
				}
				rawCont.Schema = recFields
				if dataAsset == "" {
					dataAsset = recName
				}
				contractPath = recTarget
			}
		}

		portOpts, err := ResolvePortSchemaOptions(manifest, port.outputPort, port.inputPort, rawCont.Meta.Labels, contractURN, explicitOpts, extras)
		if err != nil {
			return nil, fmt.Errorf("resolving ingestion engine for port %q: %w", portName, err)
		}

		// Recompute candidate base names and versions once metadata is discovered
		baseNames = candidateBaseNames(portName, contractURN)
		versions = candidateVersions(contractVersion)

		// 2. Generate dynamically when DLT / metadata / explicit override is active; otherwise preserve static .bigquery.json precedence.
		needsDynamicOrTransform := portOpts.IngestionEngine == IngestionEngineDLT || portOpts.IncludeDLTMetadata || explicitOpts.IngestionEngine != IngestionEngineUnspecified

		var schemaPath string
		var schemaJSON string

		if needsDynamicOrTransform {
			if contractPath != "" && len(rawCont.Schema) > 0 {
				genJSON, err := generateBigQuerySchemaJSONWithOptions(rawCont.Schema, portOpts)
				if err != nil {
					return nil, fmt.Errorf("failed generating schema JSON for port %q: %w", portName, err)
				}
				schemaJSON = genJSON
				schemaPath = ""
			} else {
				schemaPath, schemaJSON, err = discoverSchemaJSONFile(manifestDir, baseNames, versions)
				if err != nil {
					return nil, fmt.Errorf("failed looking for schema JSON for port %q: %w", portName, err)
				}
				if schemaJSON == "" {
					return nil, fmt.Errorf("%w for port %q (urn: %q)", ErrMissingContractAndSchema, portName, contractURN)
				}
				transformed, err := transformSchemaJSONWithOptions(schemaJSON, portOpts)
				if err != nil {
					return nil, fmt.Errorf("failed transforming schema JSON for port %q: %w", portName, err)
				}
				schemaJSON = transformed
			}
		} else {
			schemaPath, schemaJSON, err = discoverSchemaJSONFile(manifestDir, baseNames, versions)
			if err != nil {
				return nil, fmt.Errorf("failed looking for schema JSON for port %q: %w", portName, err)
			}
			if schemaJSON == "" {
				if contractPath != "" && len(rawCont.Schema) > 0 {
					genJSON, err := generateBigQuerySchemaJSONWithOptions(rawCont.Schema, portOpts)
					if err != nil {
						return nil, fmt.Errorf("failed generating schema JSON for port %q: %w", portName, err)
					}
					schemaJSON = genJSON
				} else {
					return nil, fmt.Errorf("%w for port %q (urn: %q)", ErrMissingContractAndSchema, portName, contractURN)
				}
			}
		}

		if contractURN != "" {
			mapKey = contractURN
		}

		resolved[mapKey] = &ResolvedContract{
			URN:          contractURN,
			Version:      contractVersion,
			Name:         portName,
			ContractPath: contractPath,
			SchemaPath:   schemaPath,
			SchemaJSON:   schemaJSON,
			ContentHash:  contentHash,
			CommitSha:    commitSha,
			DataAsset:    dataAsset,
		}
	}

	return resolved, nil
}

func candidateBaseNames(portName, contractURN string) []string {
	seen := make(map[string]struct{})
	var list []string

	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			list = append(list, s)
		}
	}

	addVariants := func(s string) {
		if s == "" {
			return
		}
		add(s)
		add(toSnakeCase(s))
		add(toKebabCase(s))
	}

	addVariants(portName)
	if contractURN != "" {
		urnName := extractContractName(contractURN)
		addVariants(urnName)
	}

	return list
}

func candidateVersions(version string) []string {
	seen := make(map[string]struct{})
	var list []string

	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			list = append(list, s)
		}
	}

	if version != "" {
		add(version)
		trimmed := strings.TrimPrefix(version, "v")
		add(trimmed)
		add("v" + trimmed)
	}

	return list
}

func extractContractName(urn string) string {
	idx := strings.LastIndex(urn, ":")
	if idx >= 0 && idx < len(urn)-1 {
		return urn[idx+1:]
	}
	return urn
}

func toSnakeCase(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "-", "_"))
}

func toKebabCase(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "_", "-"))
}

func discoverContractFile(manifestDir, explicitPath string, baseNames, versions []string) (string, error) {
	if explicitPath != "" {
		target := explicitPath
		if !filepath.IsAbs(target) {
			target = filepath.Join(manifestDir, explicitPath)
		}
		target = filepath.Clean(target)
		if fi, err := os.Stat(target); err == nil && !fi.IsDir() {
			return target, nil
		}
		return "", fmt.Errorf("explicit contract file not found: %s", target)
	}

	searchDirs := []string{
		filepath.Join(manifestDir, "contracts"),
		manifestDir,
	}

	for _, dir := range searchDirs {
		for _, baseName := range baseNames {
			// 1. Versioned patterns
			for _, v := range versions {
				patterns := []string{
					fmt.Sprintf("%s.%s.contract.yaml", baseName, v),
					fmt.Sprintf("%s.%s.contract.yml", baseName, v),
					fmt.Sprintf("%s.%s.yaml", baseName, v),
					fmt.Sprintf("%s.%s.yml", baseName, v),
				}
				for _, p := range patterns {
					candidate := filepath.Join(dir, p)
					if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
						return filepath.Clean(candidate), nil
					}
				}
			}

			// 2. Unversioned patterns
			patterns := []string{
				fmt.Sprintf("%s.contract.yaml", baseName),
				fmt.Sprintf("%s.contract.yml", baseName),
				fmt.Sprintf("%s.yaml", baseName),
				fmt.Sprintf("%s.yml", baseName),
			}
			for _, p := range patterns {
				candidate := filepath.Join(dir, p)
				if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
					return filepath.Clean(candidate), nil
				}
			}
		}
	}

	return "", nil
}

func discoverSchemaJSONFile(manifestDir string, baseNames, versions []string) (string, string, error) {
	searchDirs := []string{
		filepath.Join(manifestDir, "schemas"),
		manifestDir,
	}

	for _, dir := range searchDirs {
		for _, baseName := range baseNames {
			for _, v := range versions {
				patterns := []string{
					fmt.Sprintf("%s.%s.bigquery.json", baseName, v),
					fmt.Sprintf("%s.%s.json", baseName, v),
				}
				for _, p := range patterns {
					candidate := filepath.Join(dir, p)
					if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
						data, err := os.ReadFile(candidate)
						if err != nil {
							return "", "", fmt.Errorf("failed reading schema file %q: %w", candidate, err)
						}
						return filepath.Clean(candidate), string(data), nil
					}
				}
			}

			patterns := []string{
				fmt.Sprintf("%s.bigquery.json", baseName),
				fmt.Sprintf("%s.json", baseName),
			}
			for _, p := range patterns {
				candidate := filepath.Join(dir, p)
				if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
					data, err := os.ReadFile(candidate)
					if err != nil {
						return "", "", fmt.Errorf("failed reading schema file %q: %w", candidate, err)
					}
					return filepath.Clean(candidate), string(data), nil
				}
			}
		}
	}

	return "", "", nil
}

func generateBigQuerySchemaJSONWithOptions(fields []rawContractField, opts SchemaOptions) (string, error) {
	parsedEngine, err := ParseIngestionEngine(string(opts.IngestionEngine))
	if err != nil {
		return "", err
	}
	opts.IngestionEngine = parsedEngine

	bqFields := convertToBQFieldsWithOptions(fields, 0, opts)
	if opts.IncludeGSheetCDC {
		bqFields = prependGSheetCDCBQFields(bqFields)
	}
	if opts.IncludeDLTMetadata || opts.IncludeGSheetCDC {
		bqFields = appendDLTMetadataBQFields(bqFields)
	}
	bytes, err := json.MarshalIndent(bqFields, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed marshaling BigQuery schema JSON: %w", err)
	}
	return string(bytes), nil
}

func convertToBQFieldsWithOptions(fields []rawContractField, depth int, opts SchemaOptions) []BQFieldJSON {
	if depth > 100 {
		return nil
	}
	bqFields := make([]BQFieldJSON, len(fields))
	for i, f := range fields {
		origMode := normalizeBQMode(f.Mode)
		isVector := strings.EqualFold(strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(f.Type)), "DATA_TYPE_"), "VECTOR")
		if opts.IngestionEngine == IngestionEngineDLT && origMode == "REPEATED" {
			bqFields[i] = BQFieldJSON{
				Name:        f.Name,
				Type:        "JSON",
				Mode:        "NULLABLE",
				Description: f.Description,
				Fields:      nil,
			}
			continue
		}
		if isVector {
			bqFields[i] = BQFieldJSON{
				Name:        f.Name,
				Type:        "FLOAT",
				Mode:        "REPEATED",
				Description: f.Description,
			}
			continue
		}
		bq := BQFieldJSON{
			Name:        f.Name,
			Type:        normalizeBQType(f.Type),
			Mode:        origMode,
			Description: f.Description,
		}
		if len(f.Fields) > 0 {
			bq.Fields = convertToBQFieldsWithOptions(f.Fields, depth+1, opts)
		}
		bqFields[i] = bq
	}
	return bqFields
}

func transformSchemaJSONWithOptions(rawJSON string, opts SchemaOptions) (string, error) {
	parsedEngine, err := ParseIngestionEngine(string(opts.IngestionEngine))
	if err != nil {
		return "", err
	}
	opts.IngestionEngine = parsedEngine

	var fields []BQFieldJSON
	if err := json.Unmarshal([]byte(rawJSON), &fields); err != nil {
		return "", fmt.Errorf("failed parsing static schema JSON: %w", err)
	}
	transformed := transformBQFieldsWithOptions(fields, 0, opts)
	if opts.IncludeGSheetCDC {
		transformed = prependGSheetCDCBQFields(transformed)
	}
	if opts.IncludeDLTMetadata || opts.IncludeGSheetCDC {
		transformed = appendDLTMetadataBQFields(transformed)
	}
	outBytes, err := json.MarshalIndent(transformed, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed marshaling transformed BigQuery schema JSON: %w", err)
	}
	return string(outBytes), nil
}

func transformBQFieldsWithOptions(fields []BQFieldJSON, depth int, opts SchemaOptions) []BQFieldJSON {
	if depth > 100 {
		return nil
	}
	out := make([]BQFieldJSON, len(fields))
	for i, f := range fields {
		mode := normalizeBQMode(f.Mode)
		isVector := strings.EqualFold(strings.TrimSpace(f.Type), "FLOAT") && mode == "REPEATED"
		if opts.IngestionEngine == IngestionEngineDLT && mode == "REPEATED" && !isVector {
			out[i] = BQFieldJSON{
				Name:        f.Name,
				Type:        "JSON",
				Mode:        "NULLABLE",
				Description: f.Description,
				Fields:      nil,
			}
			continue
		}
		copied := f
		if len(f.Fields) > 0 {
			copied.Fields = transformBQFieldsWithOptions(f.Fields, depth+1, opts)
		}
		out[i] = copied
	}
	return out
}

func prependGSheetCDCBQFields(fields []BQFieldJSON) []BQFieldJSON {
	cdcCols := []BQFieldJSON{
		{
			Name:        "_sc_ingested_at",
			Type:        "TIMESTAMP",
			Mode:        "REQUIRED",
			Description: "System ingestion timestamp",
		},
		{
			Name:        "_sc_sequence",
			Type:        "INT64",
			Mode:        "REQUIRED",
			Description: "Monotonically increasing sequence number",
		},
		{
			Name:        "_sc_event_id",
			Type:        "STRING",
			Mode:        "REQUIRED",
			Description: "Unique event identifier",
		},
		{
			Name:        "_op",
			Type:        "STRING",
			Mode:        "NULLABLE",
			Description: "CDC operation (c=create, u=update, d=delete)",
		},
		{
			Name:        "_sc_editor_email",
			Type:        "STRING",
			Mode:        "NULLABLE",
			Description: "Google Drive last modifying user email (internal audit only)",
		},
	}

	existing := make(map[string]bool, len(fields))
	for _, f := range fields {
		existing[strings.ToLower(strings.TrimSpace(f.Name))] = true
	}

	out := make([]BQFieldJSON, 0, len(cdcCols)+len(fields))
	for _, c := range cdcCols {
		if !existing[strings.ToLower(c.Name)] {
			out = append(out, c)
		}
	}
	out = append(out, fields...)
	return out
}

func appendDLTMetadataBQFields(fields []BQFieldJSON) []BQFieldJSON {
	hasLoadID := false
	hasID := false
	for _, f := range fields {
		if strings.EqualFold(f.Name, "_dlt_load_id") {
			hasLoadID = true
		} else if strings.EqualFold(f.Name, "_dlt_id") {
			hasID = true
		}
	}
	if !hasLoadID {
		fields = append(fields, BQFieldJSON{
			Name:        "_dlt_load_id",
			Type:        "STRING",
			Mode:        "REQUIRED",
			Description: "DLT load identifier",
		})
	}
	if !hasID {
		fields = append(fields, BQFieldJSON{
			Name:        "_dlt_id",
			Type:        "STRING",
			Mode:        "REQUIRED",
			Description: "DLT row identifier",
		})
	}
	return fields
}

// ProtoFieldsToBigQueryFields converts Hub protobuf contract fields to BigQuery schema columns using opts.
func ProtoFieldsToBigQueryFields(fields []*hubv1.Field, opts SchemaOptions) ([]BQFieldJSON, error) {
	parsedEngine, err := ParseIngestionEngine(string(opts.IngestionEngine))
	if err != nil {
		return nil, err
	}
	opts.IngestionEngine = parsedEngine

	out, err := convertProtoFieldsToBQ(fields, nil, opts)
	if err != nil {
		return nil, err
	}
	if opts.IncludeGSheetCDC {
		out = prependGSheetCDCBQFields(out)
	}
	if opts.IncludeDLTMetadata || opts.IncludeGSheetCDC {
		out = appendDLTMetadataBQFields(out)
	}
	return out, nil
}

// ProtoFieldsToBigQueryJSON converts Hub protobuf contract fields to indented BigQuery schema JSON using opts.
func ProtoFieldsToBigQueryJSON(fields []*hubv1.Field, opts SchemaOptions) (string, error) {
	bqFields, err := ProtoFieldsToBigQueryFields(fields, opts)
	if err != nil {
		return "", err
	}
	bytes, err := json.MarshalIndent(bqFields, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed marshaling BigQuery schema JSON: %w", err)
	}
	return string(bytes), nil
}

func convertProtoFieldsToBQ(fields []*hubv1.Field, path []string, opts SchemaOptions) ([]BQFieldJSON, error) {
	if len(path) > 100 {
		return nil, fmt.Errorf("max recursion depth (%d) reached: %s", 100, strings.Join(path, " -> "))
	}
	out := make([]BQFieldJSON, 0, len(fields))
	for _, f := range fields {
		if f == nil {
			continue
		}
		origMode := mapProtoFieldMode(f.Mode)
		if opts.IngestionEngine == IngestionEngineDLT && origMode == "REPEATED" {
			out = append(out, BQFieldJSON{
				Name:        f.Name,
				Type:        "JSON",
				Mode:        "NULLABLE",
				Description: f.Description,
				Fields:      nil,
			})
			continue
		}
		if f.Type == hubv1.DataType_DATA_TYPE_VECTOR {
			out = append(out, BQFieldJSON{
				Name:        f.Name,
				Type:        "FLOAT",
				Mode:        "REPEATED",
				Description: f.Description,
			})
			continue
		}
		bqType, err := mapProtoFieldType(f.Type)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", f.Name, err)
		}
		bq := BQFieldJSON{
			Name:        f.Name,
			Type:        bqType,
			Mode:        origMode,
			Description: f.Description,
		}
		if len(f.Fields) > 0 {
			subFields, err := convertProtoFieldsToBQ(f.Fields, append(path, f.Name), opts)
			if err != nil {
				return nil, err
			}
			bq.Fields = subFields
		}
		out = append(out, bq)
	}
	return out, nil
}

func mapProtoFieldType(t hubv1.DataType) (string, error) {
	switch t {
	case hubv1.DataType_DATA_TYPE_STRING:
		return "STRING", nil
	case hubv1.DataType_DATA_TYPE_BYTES:
		return "BYTES", nil
	case hubv1.DataType_DATA_TYPE_INT64:
		return "INT64", nil
	case hubv1.DataType_DATA_TYPE_FLOAT64:
		return "FLOAT64", nil
	case hubv1.DataType_DATA_TYPE_BOOL:
		return "BOOL", nil
	case hubv1.DataType_DATA_TYPE_TIMESTAMP:
		return "TIMESTAMP", nil
	case hubv1.DataType_DATA_TYPE_DATE:
		return "DATE", nil
	case hubv1.DataType_DATA_TYPE_TIME:
		return "TIME", nil
	case hubv1.DataType_DATA_TYPE_DATETIME:
		return "DATETIME", nil
	case hubv1.DataType_DATA_TYPE_GEOGRAPHY:
		return "GEOGRAPHY", nil
	case hubv1.DataType_DATA_TYPE_NUMERIC:
		return "NUMERIC", nil
	case hubv1.DataType_DATA_TYPE_BIGNUMERIC:
		return "BIGNUMERIC", nil
	case hubv1.DataType_DATA_TYPE_STRUCT:
		return "RECORD", nil
	case hubv1.DataType_DATA_TYPE_JSON:
		return "JSON", nil
	case hubv1.DataType_DATA_TYPE_VECTOR:
		return "FLOAT", nil
	case hubv1.DataType_DATA_TYPE_UNSPECIFIED:
		return "", fmt.Errorf("data type is unspecified")
	default:
		return "", fmt.Errorf("unsupported or unknown hubv1.DataType: %d", t)
	}
}

func mapProtoFieldMode(m hubv1.FieldMode) string {
	switch m {
	case hubv1.FieldMode_FIELD_MODE_REQUIRED:
		return "REQUIRED"
	case hubv1.FieldMode_FIELD_MODE_REPEATED:
		return "REPEATED"
	case hubv1.FieldMode_FIELD_MODE_NULLABLE:
		return "NULLABLE"
	default:
		return "NULLABLE"
	}
}

func normalizeBQType(t string) string {
	t = strings.ToUpper(strings.TrimSpace(t))
	t = strings.TrimPrefix(t, "DATA_TYPE_")
	switch t {
	case "INT", "INTEGER", "INT32", "INT64":
		return "INT64"
	case "FLOAT", "DOUBLE", "FLOAT32", "FLOAT64":
		return "FLOAT64"
	case "VECTOR":
		return "FLOAT"
	case "BOOL", "BOOLEAN":
		return "BOOL"
	case "STRING":
		return "STRING"
	case "BYTES":
		return "BYTES"
	case "TIMESTAMP":
		return "TIMESTAMP"
	case "DATE":
		return "DATE"
	case "TIME":
		return "TIME"
	case "DATETIME":
		return "DATETIME"
	case "GEOGRAPHY":
		return "GEOGRAPHY"
	case "NUMERIC", "DECIMAL":
		return "NUMERIC"
	case "BIGNUMERIC":
		return "BIGNUMERIC"
	case "JSON":
		return "JSON"
	case "STRUCT", "RECORD", "OBJECT", "MESSAGE", "MAP":
		return "STRUCT"
	default:
		return t
	}
}

func normalizeBQMode(m string) string {
	m = strings.ToUpper(strings.TrimSpace(m))
	m = strings.TrimPrefix(m, "FIELD_MODE_")
	switch m {
	case "REQUIRED":
		return "REQUIRED"
	case "REPEATED", "ARRAY", "LIST":
		return "REPEATED"
	case "NULLABLE", "OPTIONAL":
		return "NULLABLE"
	case "":
		return "NULLABLE"
	default:
		return m
	}
}

// CompiledOutputPort represents a compiled public output view or direct table and its associated contract metadata.
type CompiledOutputPort struct {
	Name                          string   `json:"name"`
	URN                           string   `json:"urn"`
	Lens                          string   `json:"lens"`
	Materialization               string   `json:"materialization"`
	ViewQuery                     string   `json:"view_query"`
	ViewSQL                       string   `json:"view_sql"`
	SchemaJSON                    string   `json:"schema_json,omitempty"`
	Location                      string   `json:"location,omitempty"`
	Sensitivity                   string   `json:"sensitivity,omitempty"`
	AuthorizedRoles               []string `json:"authorized_roles,omitempty"`
	FirstLevelApprovers           []string `json:"first_level_approvers,omitempty"`
	StorageFormat                 string   `json:"storage_format"`
	ConnectionID                  string   `json:"connection_id,omitempty"`
	IcebergConnectionResourceName string   `json:"iceberg_connection_resource_name,omitempty"`
	IcebergConnectionShortID      string   `json:"iceberg_connection_short_id,omitempty"`
	IcebergConnectionProject      string   `json:"iceberg_connection_project,omitempty"`
	IcebergConnectionLocation     string   `json:"iceberg_connection_location,omitempty"`
	IcebergBucket                 string   `json:"iceberg_bucket,omitempty"`
	StorageURI                    string   `json:"storage_uri,omitempty"`
}

// CompiledPAMEntitlement represents deterministic plan-time GCP PAM entitlement
// and Terms of Use metadata compiled from lockfile ODPS and ODCS contracts.
type CompiledPAMEntitlement struct {
	EntitlementID       string   `json:"entitlement_id"`
	PortName            string   `json:"port_name"`
	PortURN             string   `json:"port_urn"`
	Lens                string   `json:"lens"`
	Sensitivity         string   `json:"sensitivity"`
	AuthorizedRoles     []string `json:"authorized_roles"`
	FirstLevelApprovers []string `json:"first_level_approvers"`
	RequiresPAM         bool     `json:"requires_pam"`
	RequiresKMSDecrypt  bool     `json:"requires_kms_decrypt"`
	TermsPurpose        string   `json:"terms_purpose"`
	TermsUsage          string   `json:"terms_usage"`
	TermsLimitations    string   `json:"terms_limitations"`
}

// CompiledInputPort represents a compiled boundary input landing table and its physical schema.
type CompiledInputPort struct {
	Name                          string `json:"name"`
	URN                           string `json:"urn"`
	RecordName                    string `json:"record_name"`
	TableName                     string `json:"table_name"`
	Source                        string `json:"source"`
	SchemaJSON                    string `json:"schema_json"`
	Location                      string `json:"location,omitempty"`
	StorageFormat                 string `json:"storage_format"`
	ConnectionID                  string `json:"connection_id,omitempty"`
	IcebergConnectionResourceName string `json:"iceberg_connection_resource_name,omitempty"`
	IcebergConnectionShortID      string `json:"iceberg_connection_short_id,omitempty"`
	IcebergConnectionProject      string `json:"iceberg_connection_project,omitempty"`
	IcebergConnectionLocation     string `json:"iceberg_connection_location,omitempty"`
	IcebergBucket                 string `json:"iceberg_bucket,omitempty"`
	StorageURI                    string `json:"storage_uri,omitempty"`
}

var (
	bqConnectionSegmentRegex = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	bqGCSBucketRegex         = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,61}[a-z0-9]$`)
	bqGCSPrefixRegex         = regexp.MustCompile(`^[a-zA-Z0-9._/-]+$`)
)

// ParsedBigQueryConnectionID holds normalized components of a BigLake Cloud Resource connection ID.
type ParsedBigQueryConnectionID struct {
	DotID        string
	ResourceName string
	Project      string
	Location     string
	ShortID      string
}

// ParsedBigQueryStorageURI holds normalized components of a BigLake Iceberg GCS storage URI.
type ParsedBigQueryStorageURI struct {
	URI    string
	Bucket string
	Prefix string
}

func hasControlOrForbiddenSQLChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			return true
		}
	}
	return strings.Contains(s, "..") ||
		strings.ContainsAny(s, "\\?#;'\"`") ||
		strings.Contains(s, "--") ||
		strings.Contains(s, "/*")
}

// NormalizeBigQueryStorageFormat normalizes BigQuery storage_format to "native" (default) or "iceberg".
func NormalizeBigQueryStorageFormat(raw string) (string, error) {
	if hasControlOrForbiddenSQLChars(raw) {
		return "", fmt.Errorf("[ERR_INVALID_ARGUMENT] unsupported storage_format %q: set physical.bigquery.storage_format to 'native' or 'iceberg'", ScrubBearerTokens(raw))
	}
	norm := strings.ToLower(strings.TrimSpace(raw))
	switch norm {
	case "", "native":
		return "native", nil
	case "iceberg":
		return "iceberg", nil
	default:
		return "", fmt.Errorf("[ERR_INVALID_ARGUMENT] unsupported storage_format %q: set physical.bigquery.storage_format to 'native' or 'iceberg'", ScrubBearerTokens(raw))
	}
}

// ParseAndNormalizeBigQueryConnectionID validates a BigLake connection_id
// ("projects/<p>/locations/<l>/connections/<id>" or "<p>.<l>.<id>") and returns both canonical forms and components.
func ParseAndNormalizeBigQueryConnectionID(raw string) (ParsedBigQueryConnectionID, error) {
	if hasControlOrForbiddenSQLChars(raw) {
		return ParsedBigQueryConnectionID{}, fmt.Errorf("[ERR_INVALID_ARGUMENT] invalid connection_id %q: use 'projects/<p>/locations/<l>/connections/<id>' or '<p>.<l>.<id>'", ScrubBearerTokens(raw))
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.IndexFunc(trimmed, unicode.IsSpace) >= 0 || strings.Contains(trimmed, "//") {
		return ParsedBigQueryConnectionID{}, fmt.Errorf("[ERR_INVALID_ARGUMENT] invalid connection_id %q: use 'projects/<p>/locations/<l>/connections/<id>' or '<p>.<l>.<id>'", ScrubBearerTokens(raw))
	}
	if strings.Contains(trimmed, "/") {
		parts := strings.Split(trimmed, "/")
		if len(parts) != 6 || parts[0] != "projects" || parts[2] != "locations" || parts[4] != "connections" ||
			!bqConnectionSegmentRegex.MatchString(parts[1]) ||
			!bqConnectionSegmentRegex.MatchString(parts[3]) ||
			!bqConnectionSegmentRegex.MatchString(parts[5]) {
			return ParsedBigQueryConnectionID{}, fmt.Errorf("[ERR_INVALID_ARGUMENT] invalid connection_id %q: use 'projects/<p>/locations/<l>/connections/<id>' or '<p>.<l>.<id>'", ScrubBearerTokens(raw))
		}
		return ParsedBigQueryConnectionID{
			DotID:        fmt.Sprintf("%s.%s.%s", parts[1], parts[3], parts[5]),
			ResourceName: trimmed,
			Project:      parts[1],
			Location:     parts[3],
			ShortID:      parts[5],
		}, nil
	}
	parts := strings.Split(trimmed, ".")
	if len(parts) != 3 ||
		!bqConnectionSegmentRegex.MatchString(parts[0]) ||
		!bqConnectionSegmentRegex.MatchString(parts[1]) ||
		!bqConnectionSegmentRegex.MatchString(parts[2]) {
		return ParsedBigQueryConnectionID{}, fmt.Errorf("[ERR_INVALID_ARGUMENT] invalid connection_id %q: use 'projects/<p>/locations/<l>/connections/<id>' or '<p>.<l>.<id>'", ScrubBearerTokens(raw))
	}
	return ParsedBigQueryConnectionID{
		DotID:        trimmed,
		ResourceName: fmt.Sprintf("projects/%s/locations/%s/connections/%s", parts[0], parts[1], parts[2]),
		Project:      parts[0],
		Location:     parts[1],
		ShortID:      parts[2],
	}, nil
}

// ParseAndNormalizeBigQueryStorageURI validates a BigLake Iceberg GCS storage_uri ("gs://<bucket>[/<prefix>]"),
// strips any single trailing slash, and returns normalized URI, bucket, and prefix.
func ParseAndNormalizeBigQueryStorageURI(raw string) (ParsedBigQueryStorageURI, error) {
	if hasControlOrForbiddenSQLChars(raw) {
		return ParsedBigQueryStorageURI{}, fmt.Errorf("[ERR_INVALID_ARGUMENT] invalid storage_uri %q: use 'gs://<bucket>[/<prefix>]'", ScrubBearerTokens(raw))
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.IndexFunc(trimmed, unicode.IsSpace) >= 0 || !strings.HasPrefix(trimmed, "gs://") {
		return ParsedBigQueryStorageURI{}, fmt.Errorf("[ERR_INVALID_ARGUMENT] invalid storage_uri %q: use 'gs://<bucket>[/<prefix>]'", ScrubBearerTokens(raw))
	}
	rest := strings.TrimPrefix(trimmed, "gs://")
	if rest == "" || strings.Contains(rest, "//") {
		return ParsedBigQueryStorageURI{}, fmt.Errorf("[ERR_INVALID_ARGUMENT] invalid storage_uri %q: use 'gs://<bucket>[/<prefix>]'", ScrubBearerTokens(raw))
	}
	rest = strings.TrimSuffix(rest, "/")
	if rest == "" {
		return ParsedBigQueryStorageURI{}, fmt.Errorf("[ERR_INVALID_ARGUMENT] invalid storage_uri %q: use 'gs://<bucket>[/<prefix>]'", ScrubBearerTokens(raw))
	}
	bucket, prefix, hasPrefix := strings.Cut(rest, "/")
	if !bqGCSBucketRegex.MatchString(bucket) {
		return ParsedBigQueryStorageURI{}, fmt.Errorf("[ERR_INVALID_ARGUMENT] invalid storage_uri %q: invalid GCS bucket name (use 'gs://<bucket>[/<prefix>]')", ScrubBearerTokens(raw))
	}
	if hasPrefix {
		if prefix == "" || !bqGCSPrefixRegex.MatchString(prefix) {
			return ParsedBigQueryStorageURI{}, fmt.Errorf("[ERR_INVALID_ARGUMENT] invalid storage_uri %q: invalid GCS object prefix (use 'gs://<bucket>[/<prefix>]')", ScrubBearerTokens(raw))
		}
		return ParsedBigQueryStorageURI{
			URI:    "gs://" + bucket + "/" + prefix,
			Bucket: bucket,
			Prefix: prefix,
		}, nil
	}
	return ParsedBigQueryStorageURI{
		URI:    "gs://" + bucket,
		Bucket: bucket,
	}, nil
}

var createViewHeaderRegex = regexp.MustCompile(`(?is)^\s*CREATE\s+(?:OR\s+REPLACE\s+)?(?:MATERIALIZED\s+)?VIEW\s+(?:IF\s+NOT\s+EXISTS\s+)?`)

func isSQLIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$'
}

func skipViewTargetIdentifier(sql string, pos int) int {
	n := len(sql)
	for pos < n {
		for pos < n && unicode.IsSpace(rune(sql[pos])) {
			pos++
		}
		if pos >= n {
			return pos
		}
		switch sql[pos] {
		case '`':
			pos++
			for pos < n && sql[pos] != '`' {
				pos++
			}
			if pos < n {
				pos++
			}
		case '"':
			pos++
			for pos < n {
				if sql[pos] == '"' {
					if pos+1 < n && sql[pos+1] == '"' {
						pos += 2
						continue
					}
					pos++
					break
				}
				pos++
			}
		default:
			if !isSQLIdentByte(sql[pos]) && sql[pos] != '-' {
				return pos
			}
			for pos < n && (isSQLIdentByte(sql[pos]) || sql[pos] == '-') {
				pos++
			}
		}
		for pos < n && unicode.IsSpace(rune(sql[pos])) {
			pos++
		}
		if pos < n && sql[pos] == '.' {
			pos++
			continue
		}
		break
	}
	return pos
}

// ExtractViewQuery extracts the pure query body from a CREATE [OR REPLACE] VIEW DDL statement,
// scanning balanced OPTIONS(...) blocks while respecting SQL string literals, quoted identifiers, and comments.
func ExtractViewQuery(viewSQL string) string {
	trimmed := strings.TrimSpace(viewSQL)
	if trimmed == "" {
		return ""
	}
	upper := strings.ToUpper(trimmed)
	if strings.HasPrefix(upper, "SELECT") && (len(upper) == len("SELECT") || !isSQLIdentByte(upper[len("SELECT")])) {
		return strings.TrimRight(trimmed, "; \t\r\n")
	}
	if strings.HasPrefix(upper, "WITH") && (len(upper) == len("WITH") || !isSQLIdentByte(upper[len("WITH")])) {
		return strings.TrimRight(trimmed, "; \t\r\n")
	}

	loc := createViewHeaderRegex.FindStringIndex(trimmed)
	if loc == nil {
		return strings.TrimRight(trimmed, "; \t\r\n")
	}

	pos := skipViewTargetIdentifier(trimmed, loc[1])
	n := len(trimmed)
	parenDepth := 0
	inSingle := false
	inDouble := false
	inBacktick := false
	inLineComment := false
	inBlockComment := false

	for i := pos; i < n; i++ {
		ch := trimmed[i]
		if inLineComment {
			if ch == '\n' {
				inLineComment = false
			}
			continue
		}
		if inBlockComment {
			if ch == '*' && i+1 < n && trimmed[i+1] == '/' {
				inBlockComment = false
				i++
			}
			continue
		}
		if inSingle {
			if ch == '\\' && i+1 < n {
				i++
				continue
			}
			if ch == '\'' {
				if i+1 < n && trimmed[i+1] == '\'' {
					i++
					continue
				}
				inSingle = false
			}
			continue
		}
		if inDouble {
			if ch == '\\' && i+1 < n {
				i++
				continue
			}
			if ch == '"' {
				if i+1 < n && trimmed[i+1] == '"' {
					i++
					continue
				}
				inDouble = false
			}
			continue
		}
		if inBacktick {
			if ch == '`' {
				inBacktick = false
			}
			continue
		}

		if ch == '-' && i+1 < n && trimmed[i+1] == '-' {
			inLineComment = true
			i++
			continue
		}
		if ch == '/' && i+1 < n && trimmed[i+1] == '*' {
			inBlockComment = true
			i++
			continue
		}
		if ch == '\'' {
			inSingle = true
			continue
		}
		if ch == '"' {
			inDouble = true
			continue
		}
		if ch == '`' {
			inBacktick = true
			continue
		}
		if ch == '(' {
			parenDepth++
			continue
		}
		if ch == ')' {
			if parenDepth > 0 {
				parenDepth--
			}
			continue
		}

		if parenDepth == 0 && (ch == 'A' || ch == 'a') && i+2 <= n && strings.EqualFold(trimmed[i:i+2], "AS") {
			prevOK := i == pos || !isSQLIdentByte(trimmed[i-1])
			nextOK := i+2 < n && (unicode.IsSpace(rune(trimmed[i+2])) || trimmed[i+2] == '(' || (trimmed[i+2] == '/' && i+3 < n && trimmed[i+3] == '*'))
			if prevOK && nextOK {
				return strings.TrimRight(strings.TrimSpace(trimmed[i+2:]), "; \t\r\n")
			}
		}
	}

	return strings.TrimRight(trimmed, "; \t\r\n")
}

// DiscoverLockDir locates the compiled .supercargo/lock directory.
// If explicitLockDir is non-empty, its existence is strictly verified.
// If omitted, candidate locations relative to manifestPath or workspace root are checked.
func DiscoverLockDir(manifestPath, productSlug, explicitLockDir string) (string, bool, error) {
	if explicitLockDir != "" {
		target := explicitLockDir
		if !filepath.IsAbs(target) && manifestPath != "" {
			target = filepath.Join(filepath.Dir(manifestPath), explicitLockDir)
		}
		target = filepath.Clean(target)
		if fi, err := os.Stat(target); err == nil && fi.IsDir() {
			return target, true, nil
		}
		if fi, err := os.Stat(filepath.Clean(explicitLockDir)); err == nil && fi.IsDir() {
			return filepath.Clean(explicitLockDir), true, nil
		}
		return "", false, fmt.Errorf("explicitly configured lock_dir %q does not exist", explicitLockDir)
	}

	manifestDir := "."
	if manifestPath != "" {
		manifestDir = filepath.Dir(manifestPath)
	}
	manifestDir = filepath.Clean(manifestDir)

	effectiveSlug := strings.TrimSpace(productSlug)
	if effectiveSlug == "" && manifestPath != "" {
		if data, err := os.ReadFile(manifestPath); err == nil {
			var raw map[string]any
			if err := yaml.Unmarshal(data, &raw); err == nil {
				metaMap, _ := raw["meta"].(map[string]any)
				urn := stringFromAny(metaMap["urn"])
				if urn == "" {
					urn = stringFromAny(raw["urn"])
				}
				effectiveSlug = deriveAuthoringProductSlug(manifestPath, raw, metaMap, urn)
			}
		}
		if effectiveSlug == "" {
			effectiveSlug = deriveAuthoringProductSlug(manifestPath, nil, nil, "")
		}
	}

	slugCandidates := candidateSlugVariants(effectiveSlug)

	var searchDirs []string
	appendLevel := func(baseDir string) {
		for _, slug := range slugCandidates {
			searchDirs = append(searchDirs, filepath.Join(baseDir, ".supercargo", "lock", slug))
		}
		searchDirs = append(searchDirs, filepath.Join(baseDir, ".supercargo", "lock"))
	}

	appendLevel(manifestDir)

	curr := manifestDir
	for i := 0; i < 4; i++ {
		parent := filepath.Dir(curr)
		if parent == curr {
			break
		}
		curr = parent
		appendLevel(curr)
	}

	for _, cand := range searchDirs {
		candClean := filepath.Clean(cand)
		if fi, err := os.Stat(candClean); err == nil && fi.IsDir() {
			return candClean, true, nil
		}
	}

	return "", false, nil
}

func candidateSlugVariants(slug string) []string {
	trimmed := strings.TrimSpace(slug)
	if trimmed == "" {
		return nil
	}
	seen := make(map[string]bool, 3)
	out := make([]string, 0, 3)
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	add(trimmed)
	add(toKebabCase(trimmed))
	add(toSnakeCase(trimmed))
	return out
}

type odpsBigQueryConfig struct {
	StorageFormat    string `yaml:"storage_format"`
	StorageFormatCam string `yaml:"storageFormat"`
	ConnectionID     string `yaml:"connection_id"`
	ConnectionIDCam  string `yaml:"connectionId"`
	StorageURI       string `yaml:"storage_uri"`
	StorageURICam    string `yaml:"storageUri"`
	Location         string `yaml:"location"`
	Project          string `yaml:"project"`
	Dataset          string `yaml:"dataset"`
	Table            string `yaml:"table"`
}

func (c *odpsBigQueryConfig) effectiveStorageFormat() string {
	if c == nil {
		return ""
	}
	if strings.TrimSpace(c.StorageFormatCam) != "" {
		return c.StorageFormatCam
	}
	return c.StorageFormat
}

func (c *odpsBigQueryConfig) effectiveConnectionID() string {
	if c == nil {
		return ""
	}
	if strings.TrimSpace(c.ConnectionIDCam) != "" {
		return c.ConnectionIDCam
	}
	return c.ConnectionID
}

func (c *odpsBigQueryConfig) effectiveStorageURI() string {
	if c == nil {
		return ""
	}
	if strings.TrimSpace(c.StorageURICam) != "" {
		return c.StorageURICam
	}
	return c.StorageURI
}

type odpsPhysicalConfig struct {
	Bigquery    *odpsBigQueryConfig `yaml:"bigquery"`
	BigQueryCam *odpsBigQueryConfig `yaml:"bigQuery"`
}

func (p *odpsPhysicalConfig) effectiveBigQuery() *odpsBigQueryConfig {
	if p == nil {
		return nil
	}
	if p.BigQueryCam != nil {
		return p.BigQueryCam
	}
	return p.Bigquery
}

type odpsOutputPort struct {
	Name            string              `yaml:"name"`
	Lens            string              `yaml:"lens"`
	Materialization string              `yaml:"materialization"`
	ContractURN     string              `yaml:"contract_urn"`
	ContractURNCam  string              `yaml:"contractUrn"`
	SourceRef       string              `yaml:"source_ref"`
	SourceRefCam    string              `yaml:"sourceRef"`
	Physical        *odpsPhysicalConfig `yaml:"physical"`
}

func (p *odpsOutputPort) effectiveContractURN() string {
	if strings.TrimSpace(p.ContractURNCam) != "" {
		return strings.TrimSpace(p.ContractURNCam)
	}
	return strings.TrimSpace(p.ContractURN)
}

func (p *odpsOutputPort) effectiveSourceRef() string {
	if strings.TrimSpace(p.SourceRefCam) != "" {
		return strings.TrimSpace(p.SourceRefCam)
	}
	return strings.TrimSpace(p.SourceRef)
}

type odpsInputPort struct {
	Name           string              `yaml:"name"`
	Source         string              `yaml:"source"`
	Type           string              `yaml:"type"`
	ContractURN    string              `yaml:"contract_urn"`
	ContractURNCam string              `yaml:"contractUrn"`
	Physical       *odpsPhysicalConfig `yaml:"physical"`
}

type odpsTransformationPort struct {
	Name             string   `yaml:"name"`
	TargetOutputs    []string `yaml:"target_outputs"`
	TargetOutputsCam []string `yaml:"targetOutputs"`
}

type odpsLockDocument struct {
	ID                     string                   `yaml:"id"`
	Location               string                   `yaml:"location"`
	OutputPorts            []odpsOutputPort         `yaml:"output_ports"`
	OutputPortsCam         []odpsOutputPort         `yaml:"outputPorts"`
	InputPorts             []odpsInputPort          `yaml:"input_ports"`
	InputPortsCam          []odpsInputPort          `yaml:"inputPorts"`
	TransformationPorts    []odpsTransformationPort `yaml:"transformation_ports"`
	TransformationPortsCam []odpsTransformationPort `yaml:"transformationPorts"`
}

type resolvedIcebergMetadata struct {
	StorageFormat                 string
	ConnectionID                  string
	IcebergConnectionResourceName string
	IcebergConnectionShortID      string
	IcebergConnectionProject      string
	IcebergConnectionLocation     string
	IcebergBucket                 string
	StorageURI                    string
	Location                      string
}

type validatedODPSLock struct {
	ProductSlug            string
	Location               string
	OrderedOutputs         []odpsOutputPort
	OutputsByName          map[string]odpsOutputPort
	OrderedInputs          []odpsInputPort
	InputsByName           map[string]odpsInputPort
	ResolvedOutputIceberg  map[string]resolvedIcebergMetadata
	ResolvedInputIceberg   map[string]resolvedIcebergMetadata
	DirectTableOutputNames map[string]bool
}

func resolveContainedLockFile(lockDir, candidatePath string) (string, bool, error) {
	absLock, err := filepath.Abs(lockDir)
	if err != nil {
		return "", false, fmt.Errorf("resolving lock dir %q: %s", ScrubBearerTokens(lockDir), ScrubBearerTokens(err.Error()))
	}
	realLock := absLock
	if evalLock, err := filepath.EvalSymlinks(absLock); err == nil {
		realLock = evalLock
	}
	if _, err := os.Lstat(candidatePath); err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("stat lockfile %q: %s", ScrubBearerTokens(candidatePath), ScrubBearerTokens(err.Error()))
	}
	realTarget, err := filepath.EvalSymlinks(candidatePath)
	if err != nil {
		return "", false, fmt.Errorf("resolving lockfile %q: %s", ScrubBearerTokens(candidatePath), ScrubBearerTokens(err.Error()))
	}
	rel, err := filepath.Rel(realLock, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false, fmt.Errorf("[E_LOCKFILE_PATH_TRAVERSAL] lockfile %q escapes lock directory %q", ScrubBearerTokens(candidatePath), ScrubBearerTokens(realLock))
	}
	return realTarget, true, nil
}

func validateODPSBigQueryPort(portKind, portName string, bq *odpsBigQueryConfig) (resolvedIcebergMetadata, error) {
	meta := resolvedIcebergMetadata{StorageFormat: "native"}
	if bq == nil {
		return meta, nil
	}
	meta.Location = strings.TrimSpace(bq.Location)
	sf, err := NormalizeBigQueryStorageFormat(bq.effectiveStorageFormat())
	if err != nil {
		return resolvedIcebergMetadata{}, fmt.Errorf("%s %q: %s", portKind, ScrubBearerTokens(portName), ScrubBearerTokens(err.Error()))
	}
	meta.StorageFormat = sf
	rawConn := strings.TrimSpace(bq.effectiveConnectionID())
	rawURI := strings.TrimSpace(bq.effectiveStorageURI())
	if sf == "native" {
		if rawConn != "" || rawURI != "" {
			return resolvedIcebergMetadata{}, fmt.Errorf("[ERR_INVALID_ARGUMENT] %s %q sets connection_id/storage_uri with native storage_format: set storage_format: 'iceberg' or remove connection_id and storage_uri from native BigQuery ports", portKind, ScrubBearerTokens(portName))
		}
		return meta, nil
	}

	parsedConn, err := ParseAndNormalizeBigQueryConnectionID(rawConn)
	if err != nil {
		return resolvedIcebergMetadata{}, fmt.Errorf("%s %q: %s", portKind, ScrubBearerTokens(portName), ScrubBearerTokens(err.Error()))
	}
	parsedURI, err := ParseAndNormalizeBigQueryStorageURI(rawURI)
	if err != nil {
		return resolvedIcebergMetadata{}, fmt.Errorf("%s %q: %s", portKind, ScrubBearerTokens(portName), ScrubBearerTokens(err.Error()))
	}
	meta.ConnectionID = parsedConn.DotID
	meta.IcebergConnectionResourceName = parsedConn.ResourceName
	meta.IcebergConnectionShortID = parsedConn.ShortID
	meta.IcebergConnectionProject = parsedConn.Project
	meta.IcebergConnectionLocation = parsedConn.Location
	meta.IcebergBucket = parsedURI.Bucket
	meta.StorageURI = parsedURI.URI
	return meta, nil
}

func readAndValidateODPSLock(lockDir string, extras ...ManifestExtras) (*validatedODPSLock, error) {
	state := &validatedODPSLock{
		OutputsByName:          make(map[string]odpsOutputPort),
		InputsByName:           make(map[string]odpsInputPort),
		ResolvedOutputIceberg:  make(map[string]resolvedIcebergMetadata),
		ResolvedInputIceberg:   make(map[string]resolvedIcebergMetadata),
		DirectTableOutputNames: make(map[string]bool),
	}
	if strings.TrimSpace(lockDir) == "" {
		return state, nil
	}

	odpsPath := filepath.Join(lockDir, "dataproduct.odps.yaml")
	realODPS, exists, err := resolveContainedLockFile(lockDir, odpsPath)
	if err != nil {
		return nil, err
	}
	if !exists {
		return state, nil
	}

	data, err := os.ReadFile(realODPS)
	if err != nil {
		return nil, fmt.Errorf("reading ODPS lockfile %q: %s", ScrubBearerTokens(odpsPath), ScrubBearerTokens(err.Error()))
	}

	var doc odpsLockDocument
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing ODPS lockfile %q: %s", ScrubBearerTokens(odpsPath), ScrubBearerTokens(err.Error()))
	}

	state.Location = strings.TrimSpace(doc.Location)
	if doc.ID != "" {
		slug := doc.ID
		if idx := strings.LastIndex(doc.ID, ":"); idx >= 0 && idx < len(doc.ID)-1 {
			slug = doc.ID[idx+1:]
		}
		state.ProductSlug = strings.TrimSpace(slug)
	}

	allInputs := make([]odpsInputPort, 0, len(doc.InputPortsCam)+len(doc.InputPorts))
	allInputs = append(allInputs, doc.InputPortsCam...)
	allInputs = append(allInputs, doc.InputPorts...)
	for _, in := range allInputs {
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" {
			continue
		}
		if _, exists := state.InputsByName[in.Name]; !exists {
			state.InputsByName[in.Name] = in
			state.OrderedInputs = append(state.OrderedInputs, in)
		}
	}

	allOutputs := make([]odpsOutputPort, 0, len(doc.OutputPortsCam)+len(doc.OutputPorts))
	allOutputs = append(allOutputs, doc.OutputPortsCam...)
	allOutputs = append(allOutputs, doc.OutputPorts...)
	for _, p := range allOutputs {
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" {
			continue
		}
		if _, exists := state.OutputsByName[p.Name]; !exists {
			state.OutputsByName[p.Name] = p
			state.OrderedOutputs = append(state.OrderedOutputs, p)
		}
	}

	var ext ManifestExtras
	if len(extras) > 0 {
		ext = extras[0]
	}

	transformNames := make(map[string]bool, len(doc.TransformationPortsCam)+len(doc.TransformationPorts)+len(ext.TransformNames))
	transformTargets := make(map[string]bool, len(doc.TransformationPortsCam)+len(doc.TransformationPorts)+len(ext.TransformTargets))
	for k, v := range ext.TransformNames {
		if v {
			transformNames[k] = true
		}
	}
	for k, v := range ext.TransformTargets {
		if v {
			transformTargets[k] = true
		}
	}
	allTransforms := make([]odpsTransformationPort, 0, len(doc.TransformationPortsCam)+len(doc.TransformationPorts))
	allTransforms = append(allTransforms, doc.TransformationPortsCam...)
	allTransforms = append(allTransforms, doc.TransformationPorts...)
	for _, tr := range allTransforms {
		if n := strings.TrimSpace(tr.Name); n != "" {
			transformNames[n] = true
		}
		for _, tgt := range tr.TargetOutputsCam {
			if t := strings.TrimSpace(tgt); t != "" {
				transformTargets[t] = true
			}
		}
		for _, tgt := range tr.TargetOutputs {
			if t := strings.TrimSpace(tgt); t != "" {
				transformTargets[t] = true
			}
		}
	}

	type siblingCheck struct {
		portName string
		meta     resolvedIcebergMetadata
	}
	type uriOwner struct {
		tableKey  string
		ownerDesc string
	}
	bySourceRef := make(map[string]siblingCheck, len(state.OrderedOutputs))
	declaredInputIceberg := make(map[string]resolvedIcebergMetadata, len(state.OrderedInputs))
	seenURIs := make(map[string]uriOwner, len(state.OrderedOutputs)+len(state.OrderedInputs))

	for _, in := range state.OrderedInputs {
		if in.Physical == nil {
			continue
		}
		bq := in.Physical.effectiveBigQuery()
		if bq == nil {
			continue
		}
		meta, err := validateODPSBigQueryPort("input", in.Name, bq)
		if err != nil {
			return nil, err
		}
		if meta.StorageFormat == "iceberg" {
			tableKey := "staging:" + in.Name
			if prev, exists := seenURIs[meta.StorageURI]; exists && prev.tableKey != tableKey {
				return nil, fmt.Errorf("[ERR_INVALID_ARGUMENT] input %q shares storage_uri %q with distinct BigLake table on %q", ScrubBearerTokens(in.Name), ScrubBearerTokens(meta.StorageURI), ScrubBearerTokens(prev.ownerDesc))
			}
			seenURIs[meta.StorageURI] = uriOwner{tableKey: tableKey, ownerDesc: in.Name}
			declaredInputIceberg[in.Name] = meta
			state.ResolvedInputIceberg[in.Name] = meta
		}
	}

	for _, op := range state.OrderedOutputs {
		mat := strings.ToLower(strings.TrimSpace(op.Materialization))
		if mat == "table" {
			state.DirectTableOutputNames[op.Name] = true
		}

		var bq *odpsBigQueryConfig
		if op.Physical != nil {
			bq = op.Physical.effectiveBigQuery()
		}
		meta, err := validateODPSBigQueryPort("output", op.Name, bq)
		if err != nil {
			return nil, err
		}
		state.ResolvedOutputIceberg[op.Name] = meta

		srcRef := op.effectiveSourceRef()
		if srcRef == "" && ext.OutputSourceRefs != nil {
			srcRef = strings.TrimSpace(ext.OutputSourceRefs[op.Name])
		}
		isTransformBacked := transformTargets[op.Name] || (srcRef != "" && transformNames[srcRef])
		if mat != "table" && !isTransformBacked && srcRef == "" && len(state.OrderedInputs) == 1 {
			srcRef = state.OrderedInputs[0].Name
		}

		if mat != "table" && !isTransformBacked && srcRef != "" {
			if declaredInMeta, hasDeclaredIn := declaredInputIceberg[srcRef]; hasDeclaredIn {
				if meta.StorageFormat == "native" {
					if bq != nil {
						return nil, fmt.Errorf("[ERR_INVALID_ARGUMENT] output %q and input %q share source_ref %q but declare inconsistent BigQuery storage settings (storage_format, connection_id, storage_uri)", ScrubBearerTokens(op.Name), ScrubBearerTokens(srcRef), ScrubBearerTokens(srcRef))
					}
					loc := meta.Location
					meta = declaredInMeta
					if loc != "" {
						meta.Location = loc
					}
					state.ResolvedOutputIceberg[op.Name] = meta
				} else if !sameBigQueryStorageConfig(declaredInMeta, meta) {
					return nil, fmt.Errorf("[ERR_INVALID_ARGUMENT] output %q and input %q share source_ref %q but declare inconsistent BigQuery storage settings (storage_format, connection_id, storage_uri)", ScrubBearerTokens(op.Name), ScrubBearerTokens(srcRef), ScrubBearerTokens(srcRef))
				}
			}
			if prev, exists := bySourceRef[srcRef]; exists {
				if !sameBigQueryStorageConfig(prev.meta, meta) {
					return nil, fmt.Errorf("[ERR_INVALID_ARGUMENT] outputs %q and %q share source_ref %q but declare inconsistent BigQuery storage settings (storage_format, connection_id, storage_uri)", ScrubBearerTokens(prev.portName), ScrubBearerTokens(op.Name), ScrubBearerTokens(srcRef))
				}
			} else {
				bySourceRef[srcRef] = siblingCheck{portName: op.Name, meta: meta}
			}
			if meta.StorageFormat == "iceberg" {
				if existingInMeta, hasIn := state.ResolvedInputIceberg[srcRef]; hasIn && !sameBigQueryStorageConfig(existingInMeta, meta) {
					return nil, fmt.Errorf("[ERR_INVALID_ARGUMENT] output %q and input %q share source_ref %q but declare inconsistent BigQuery storage settings (storage_format, connection_id, storage_uri)", ScrubBearerTokens(op.Name), ScrubBearerTokens(srcRef), ScrubBearerTokens(srcRef))
				}
				state.ResolvedInputIceberg[srcRef] = meta
			}
		}

		if meta.StorageFormat == "iceberg" {
			var tableKey string
			switch {
			case mat == "table":
				tableKey = "direct:" + op.Name
			case !isTransformBacked && srcRef != "":
				tableKey = "staging:" + srcRef
			default:
				tableKey = "output:" + op.Name
			}
			if prev, exists := seenURIs[meta.StorageURI]; exists && prev.tableKey != tableKey {
				return nil, fmt.Errorf("[ERR_INVALID_ARGUMENT] output %q shares storage_uri %q with distinct BigLake table on %q", ScrubBearerTokens(op.Name), ScrubBearerTokens(meta.StorageURI), ScrubBearerTokens(prev.ownerDesc))
			}
			seenURIs[meta.StorageURI] = uriOwner{tableKey: tableKey, ownerDesc: op.Name}
		}
	}

	return state, nil
}

func sameBigQueryStorageConfig(a, b resolvedIcebergMetadata) bool {
	return a.StorageFormat == b.StorageFormat &&
		a.ConnectionID == b.ConnectionID &&
		a.StorageURI == b.StorageURI
}

func effectivePortLocation(portLoc, lockLoc string) string {
	if loc := strings.TrimSpace(portLoc); loc != "" {
		return loc
	}
	return strings.TrimSpace(lockLoc)
}

// LoadCompiledLocation reads and validates dataproduct.odps.yaml in lockDir and returns the
// resolved BigQuery location fallback (top-level odps.Location, or first non-empty port location).
func LoadCompiledLocation(lockDir string) (string, error) {
	state, err := readAndValidateODPSLock(lockDir)
	if err != nil {
		return "", err
	}
	if state == nil {
		return "", nil
	}
	if state.Location != "" {
		return state.Location, nil
	}
	for _, op := range state.OrderedOutputs {
		if loc := strings.TrimSpace(state.ResolvedOutputIceberg[op.Name].Location); loc != "" {
			return loc, nil
		}
	}
	for _, in := range state.OrderedInputs {
		if loc := strings.TrimSpace(state.ResolvedInputIceberg[in.Name].Location); loc != "" {
			return loc, nil
		}
	}
	return "", nil
}

func newCompiledOutputPort(portName, urn, lens, mat, viewQuery, viewSQL, schemaJSON string, meta compiledContractMeta, iceMeta resolvedIcebergMetadata, lockLoc string) *CompiledOutputPort {
	storageFormat := iceMeta.StorageFormat
	if storageFormat == "" {
		storageFormat = "native"
	}
	return &CompiledOutputPort{
		Name:                          portName,
		URN:                           urn,
		Lens:                          lens,
		Materialization:               mat,
		ViewQuery:                     viewQuery,
		ViewSQL:                       viewSQL,
		SchemaJSON:                    schemaJSON,
		Location:                      effectivePortLocation(iceMeta.Location, lockLoc),
		Sensitivity:                   meta.Sensitivity,
		AuthorizedRoles:               meta.AuthorizedRoles,
		FirstLevelApprovers:           meta.FirstLevelApprovers,
		StorageFormat:                 storageFormat,
		ConnectionID:                  iceMeta.ConnectionID,
		IcebergConnectionResourceName: iceMeta.IcebergConnectionResourceName,
		IcebergConnectionShortID:      iceMeta.IcebergConnectionShortID,
		IcebergConnectionProject:      iceMeta.IcebergConnectionProject,
		IcebergConnectionLocation:     iceMeta.IcebergConnectionLocation,
		IcebergBucket:                 iceMeta.IcebergBucket,
		StorageURI:                    iceMeta.StorageURI,
	}
}

func newCompiledInputPort(portName, urn, recordName, source, schemaJSON string, iceMeta resolvedIcebergMetadata, lockLoc string) *CompiledInputPort {
	storageFormat := iceMeta.StorageFormat
	if storageFormat == "" {
		storageFormat = "native"
	}
	return &CompiledInputPort{
		Name:                          portName,
		URN:                           urn,
		RecordName:                    recordName,
		TableName:                     recordName,
		Source:                        source,
		SchemaJSON:                    schemaJSON,
		Location:                      effectivePortLocation(iceMeta.Location, lockLoc),
		StorageFormat:                 storageFormat,
		ConnectionID:                  iceMeta.ConnectionID,
		IcebergConnectionResourceName: iceMeta.IcebergConnectionResourceName,
		IcebergConnectionShortID:      iceMeta.IcebergConnectionShortID,
		IcebergConnectionProject:      iceMeta.IcebergConnectionProject,
		IcebergConnectionLocation:     iceMeta.IcebergConnectionLocation,
		IcebergBucket:                 iceMeta.IcebergBucket,
		StorageURI:                    iceMeta.StorageURI,
	}
}

func readODPSOutputPorts(lockDir string) (string, []odpsOutputPort, map[string]odpsOutputPort) {
	state, err := readAndValidateODPSLock(lockDir)
	if err != nil || state == nil {
		return "", nil, make(map[string]odpsOutputPort)
	}
	return state.ProductSlug, state.OrderedOutputs, state.OutputsByName
}

type odcsTermsDescription struct {
	Purpose     string `yaml:"purpose"`
	Usage       string `yaml:"usage"`
	Limitations string `yaml:"limitations"`
}

func (d *odcsTermsDescription) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		if value.Tag == "!!null" {
			*d = odcsTermsDescription{}
			return nil
		}
		var s string
		if err := value.Decode(&s); err != nil {
			return err
		}
		d.Purpose = s
		return nil
	}
	type rawDesc odcsTermsDescription
	var raw rawDesc
	if err := value.Decode(&raw); err != nil {
		return err
	}
	*d = odcsTermsDescription(raw)
	return nil
}

type compiledContractMeta struct {
	PortName            string
	URN                 string
	Lens                string
	Sensitivity         string
	AuthorizedRoles     []string
	FirstLevelApprovers []string
	TermsPurpose        string
	TermsUsage          string
	TermsLimitations    string
}

func hasIAMPrincipalPrefix(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "user:") ||
		strings.HasPrefix(lower, "group:") ||
		strings.HasPrefix(lower, "serviceaccount:") ||
		strings.HasPrefix(lower, "domain:")
}

func normalizeSensitivityTier(raw string) (string, int) {
	norm := strings.ToUpper(strings.TrimSpace(raw))
	norm = strings.TrimPrefix(norm, "SENSITIVITY_LEVEL_")
	switch norm {
	case "PUBLIC":
		return "PUBLIC", 1
	case "INTERNAL":
		return "INTERNAL", 2
	case "CONFIDENTIAL":
		return "CONFIDENTIAL", 3
	case "RESTRICTED":
		return "RESTRICTED", 4
	default:
		return "", 0
	}
}

func parseCompiledContractMeta(data []byte, filePortName string, rejectBilateralIAM bool) (compiledContractMeta, error) {
	type odcsProperty struct {
		Classification string         `yaml:"classification"`
		Tags           []string       `yaml:"tags"`
		Properties     []odcsProperty `yaml:"properties"`
	}
	type odcsSchemaObj struct {
		Properties []odcsProperty `yaml:"properties"`
	}
	type odcsRole struct {
		Role                string `yaml:"role"`
		Access              string `yaml:"access"`
		FirstLevelApprovers string `yaml:"firstLevelApprovers"`
	}
	type odcsServer struct {
		Roles []odcsRole `yaml:"roles"`
	}
	type odcsCustomProp struct {
		Property string `yaml:"property"`
		Value    any    `yaml:"value"`
	}
	type rawODCS struct {
		ID          string               `yaml:"id"`
		Name        string               `yaml:"name"`
		Description odcsTermsDescription `yaml:"description"`
		TermsOfUse  odcsTermsDescription `yaml:"terms_of_use"`
		Meta        struct {
			URN    string            `yaml:"urn"`
			ID     string            `yaml:"id"`
			Labels map[string]string `yaml:"labels"`
		} `yaml:"meta"`
		Roles            []odcsRole       `yaml:"roles"`
		Servers          []odcsServer     `yaml:"servers"`
		CustomProperties []odcsCustomProp `yaml:"customProperties"`
		Schema           []odcsSchemaObj  `yaml:"schema"`
	}

	var doc rawODCS
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return compiledContractMeta{}, fmt.Errorf("parsing ODCS contract YAML: %s", ScrubBearerTokens(err.Error()))
	}

	urn := strings.TrimSpace(doc.ID)
	if urn == "" {
		urn = strings.TrimSpace(doc.Meta.URN)
	}
	if urn == "" {
		urn = strings.TrimSpace(doc.Meta.ID)
	}

	portName := strings.TrimSpace(doc.Name)
	if portName == "" {
		portName = strings.TrimSpace(filePortName)
	}

	maxSens := ""
	maxRank := 0
	considerSens := func(raw string) {
		if tier, rank := normalizeSensitivityTier(raw); rank > maxRank {
			maxSens = tier
			maxRank = rank
		}
	}

	lens := ""
	for _, cp := range doc.CustomProperties {
		prop := strings.ToLower(strings.TrimSpace(cp.Property))
		valStr := strings.TrimSpace(fmt.Sprint(cp.Value))
		if cp.Value == nil {
			valStr = ""
		}
		switch prop {
		case "x-sc-sensitivity", "supercargo.sensitivity", "sensitivity":
			considerSens(valStr)
		case "x-sc-lens", "supercargo.lens", "lens":
			if lens == "" && valStr != "" {
				lens = strings.ToLower(valStr)
			}
		}
	}
	for _, k := range []string{"x-sc-sensitivity", "supercargo.sensitivity", "sensitivity"} {
		considerSens(doc.Meta.Labels[k])
	}
	for _, k := range []string{"x-sc-lens", "supercargo.lens", "lens"} {
		if lens == "" && strings.TrimSpace(doc.Meta.Labels[k]) != "" {
			lens = strings.ToLower(strings.TrimSpace(doc.Meta.Labels[k]))
		}
	}

	var walkProps func([]odcsProperty)
	walkProps = func(props []odcsProperty) {
		for _, p := range props {
			considerSens(p.Classification)
			for _, tag := range p.Tags {
				if strings.EqualFold(strings.TrimSpace(tag), "pii:true") {
					considerSens("CONFIDENTIAL")
				}
			}
			if len(p.Properties) > 0 {
				walkProps(p.Properties)
			}
		}
	}
	for _, obj := range doc.Schema {
		walkProps(obj.Properties)
	}

	rolesCap := len(doc.Roles)
	for _, srv := range doc.Servers {
		rolesCap += len(srv.Roles)
	}
	rolesInput := make([]odcsRole, 0, rolesCap)
	rolesInput = append(rolesInput, doc.Roles...)
	for _, srv := range doc.Servers {
		if len(srv.Roles) > 0 {
			rolesInput = append(rolesInput, srv.Roles...)
		}
	}

	roleSet := make(map[string]struct{}, len(rolesInput))
	approverSet := make(map[string]struct{}, len(rolesInput))
	for _, r := range rolesInput {
		roleVal := strings.TrimSpace(r.Role)
		if roleVal != "" {
			if hasIAMPrincipalPrefix(roleVal) {
				if rejectBilateralIAM {
					return compiledContractMeta{}, fmt.Errorf("[E_BILATERAL_GRANT_PROHIBITED] bilateral IAM principal %q is prohibited in ODCS roles[] for port %q", ScrubBearerTokens(roleVal), ScrubBearerTokens(portName))
				}
			} else {
				roleSet[roleVal] = struct{}{}
			}
		}
		appVal := strings.TrimSpace(r.FirstLevelApprovers)
		if appVal != "" {
			if hasIAMPrincipalPrefix(appVal) {
				if rejectBilateralIAM {
					return compiledContractMeta{}, fmt.Errorf("[E_BILATERAL_GRANT_PROHIBITED] bilateral IAM principal %q is prohibited in ODCS firstLevelApprovers for port %q", ScrubBearerTokens(appVal), ScrubBearerTokens(portName))
				}
			} else {
				approverSet[appVal] = struct{}{}
			}
		}
	}

	authorizedRoles := make([]string, 0, len(roleSet))
	for r := range roleSet {
		authorizedRoles = append(authorizedRoles, r)
	}
	sort.Strings(authorizedRoles)

	firstLevelApprovers := make([]string, 0, len(approverSet))
	for a := range approverSet {
		firstLevelApprovers = append(firstLevelApprovers, a)
	}
	sort.Strings(firstLevelApprovers)

	purpose := strings.TrimSpace(doc.Description.Purpose)
	if purpose == "" {
		purpose = strings.TrimSpace(doc.TermsOfUse.Purpose)
	}
	usage := strings.TrimSpace(doc.Description.Usage)
	if usage == "" {
		usage = strings.TrimSpace(doc.TermsOfUse.Usage)
	}
	limitations := strings.TrimSpace(doc.Description.Limitations)
	if limitations == "" {
		limitations = strings.TrimSpace(doc.TermsOfUse.Limitations)
	}

	return compiledContractMeta{
		PortName:            portName,
		URN:                 urn,
		Lens:                lens,
		Sensitivity:         maxSens,
		AuthorizedRoles:     authorizedRoles,
		FirstLevelApprovers: firstLevelApprovers,
		TermsPurpose:        purpose,
		TermsUsage:          usage,
		TermsLimitations:    limitations,
	}, nil
}

func readContainedDirectTableSchema(lockDir, portName string) (string, error) {
	schemaPath := filepath.Join(lockDir, "schemas", portName+".schema.json")
	realSchema, exists, err := resolveContainedLockFile(lockDir, schemaPath)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", nil
	}
	data, err := os.ReadFile(realSchema)
	if err != nil {
		return "", fmt.Errorf("reading direct table schema %q: %s", ScrubBearerTokens(schemaPath), ScrubBearerTokens(err.Error()))
	}
	return string(data), nil
}

// LoadCompiledOutputs reads compiled view SQL files, direct table schemas, and ODCS contracts from the lock directory.
func LoadCompiledOutputs(lockDir, productSlug string, extras ...ManifestExtras) (map[string]*CompiledOutputPort, error) {
	odpsState, err := readAndValidateODPSLock(lockDir, extras...)
	if err != nil {
		return nil, err
	}
	odpsPorts := odpsState.OutputsByName

	contractsDir := filepath.Join(lockDir, "contracts")
	contractMetas := make(map[string]compiledContractMeta)
	if entries, err := os.ReadDir(contractsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasSuffix(name, ".odcs.yaml") || strings.HasSuffix(name, ".yaml") {
				portName := strings.TrimSuffix(strings.TrimSuffix(name, ".odcs.yaml"), ".yaml")
				cData, err := os.ReadFile(filepath.Join(contractsDir, name))
				if err == nil {
					if meta, err := parseCompiledContractMeta(cData, portName, false); err == nil {
						contractMetas[portName] = meta
					}
				}
			}
		}
	}

	viewsDir := filepath.Join(lockDir, "views")
	var viewEntries []os.DirEntry
	if fi, err := os.Stat(viewsDir); err == nil && fi.IsDir() {
		viewEntries, err = os.ReadDir(viewsDir)
		if err != nil {
			return nil, fmt.Errorf("reading views directory %q: %w", viewsDir, err)
		}
	}

	outputs := make(map[string]*CompiledOutputPort, len(viewEntries)+len(odpsState.OrderedOutputs))
	seenOutputNames := make(map[string]bool, len(viewEntries)+len(odpsState.OrderedOutputs))

	for _, e := range viewEntries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		portName := strings.TrimSuffix(e.Name(), ".sql")
		filePath := filepath.Join(viewsDir, e.Name())
		sqlBytes, err := os.ReadFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("reading view file %q: %w", filePath, err)
		}

		viewSQL := string(sqlBytes)
		viewQuery := ExtractViewQuery(viewSQL)

		lens := ""
		mat := "view"
		urn := ""
		if op, ok := odpsPorts[portName]; ok {
			lens = op.Lens
			if op.Materialization != "" {
				mat = op.Materialization
			}
			urn = op.effectiveContractURN()
		}

		meta := contractMetas[portName]
		if urn == "" {
			urn = meta.URN
		}
		if urn == "" {
			urn = fmt.Sprintf("urn:supercargo:hub:contract:%s-%s:v1", productSlug, portName)
		}
		if lens == "" {
			lens = meta.Lens
		}
		if lens == "" && !strings.EqualFold(strings.TrimSpace(mat), "table") {
			lens = inferLensFromName(portName)
		}

		schemaJSON := ""
		if strings.EqualFold(strings.TrimSpace(mat), "table") {
			schemaJSON, err = readContainedDirectTableSchema(lockDir, portName)
			if err != nil {
				return nil, err
			}
		}

		iceMeta := odpsState.ResolvedOutputIceberg[portName]

		mapKey := urn
		if _, exists := outputs[mapKey]; exists {
			return nil, fmt.Errorf("duplicate collision-resistant collection key %q", mapKey)
		}

		seenOutputNames[portName] = true
		outputs[mapKey] = newCompiledOutputPort(portName, urn, lens, mat, viewQuery, viewSQL, schemaJSON, meta, iceMeta, odpsState.Location)
	}

	for _, op := range odpsState.OrderedOutputs {
		if seenOutputNames[op.Name] {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(op.Materialization), "table") {
			continue
		}
		meta := contractMetas[op.Name]
		urn := op.effectiveContractURN()
		if urn == "" {
			urn = meta.URN
		}
		if urn == "" {
			urn = fmt.Sprintf("urn:supercargo:hub:contract:%s-%s:v1", productSlug, op.Name)
		}
		lens := strings.TrimSpace(op.Lens)
		if lens == "" {
			lens = meta.Lens
		}

		schemaJSON, err := readContainedDirectTableSchema(lockDir, op.Name)
		if err != nil {
			return nil, err
		}

		iceMeta := odpsState.ResolvedOutputIceberg[op.Name]

		mapKey := urn
		if _, exists := outputs[mapKey]; exists {
			return nil, fmt.Errorf("duplicate collision-resistant collection key %q", mapKey)
		}

		seenOutputNames[op.Name] = true
		outputs[mapKey] = newCompiledOutputPort(op.Name, urn, lens, "table", "", "", schemaJSON, meta, iceMeta, odpsState.Location)
	}

	return outputs, nil
}

// LoadCompiledPAMEntitlements reads dataproduct.odps.yaml and contracts/*.odcs.yaml
// directly from lockDir so both view-backed AND transform-backed outputs (without views/*.sql)
// produce deterministic plan-time PAM entitlement metadata keyed by port slug.
func LoadCompiledPAMEntitlements(lockDir, productSlug string) (map[string]CompiledPAMEntitlement, error) {
	if strings.TrimSpace(lockDir) == "" {
		return make(map[string]CompiledPAMEntitlement), nil
	}
	if fi, err := os.Stat(lockDir); err != nil || !fi.IsDir() {
		return make(map[string]CompiledPAMEntitlement), nil
	}

	odpsSlug, odpsOrdered, _ := readODPSOutputPorts(lockDir)
	effectiveSlug := strings.TrimSpace(productSlug)
	if effectiveSlug == "" {
		effectiveSlug = odpsSlug
	}

	contractsDir := filepath.Join(lockDir, "contracts")
	contractsByPort := make(map[string]compiledContractMeta)
	contractsByURN := make(map[string]compiledContractMeta)
	var contractOrder []string

	if entries, err := os.ReadDir(contractsDir); err == nil {
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if !strings.HasSuffix(name, ".odcs.yaml") && !strings.HasSuffix(name, ".yaml") {
				continue
			}
			filePortName := strings.TrimSuffix(strings.TrimSuffix(name, ".odcs.yaml"), ".yaml")
			cData, err := os.ReadFile(filepath.Join(contractsDir, name))
			if err != nil {
				return nil, fmt.Errorf("reading contract file %q: %s", ScrubBearerTokens(filepath.Join(contractsDir, name)), ScrubBearerTokens(err.Error()))
			}
			meta, err := parseCompiledContractMeta(cData, filePortName, true)
			if err != nil {
				return nil, errors.New(ScrubBearerTokens(err.Error()))
			}
			contractsByPort[filePortName] = meta
			if meta.PortName != "" && meta.PortName != filePortName {
				contractsByPort[meta.PortName] = meta
			}
			if meta.URN != "" {
				contractsByURN[meta.URN] = meta
			}
			contractOrder = append(contractOrder, filePortName)
		}
	}

	entitlements := make(map[string]CompiledPAMEntitlement, len(odpsOrdered)+len(contractOrder))
	matchedPorts := make(map[string]bool, len(odpsOrdered)+len(contractOrder))
	matchedURNs := make(map[string]bool, len(odpsOrdered)+len(contractOrder))

	buildEntry := func(portName, odpsLens, odpsURN string, meta compiledContractMeta) CompiledPAMEntitlement {
		urn := strings.TrimSpace(odpsURN)
		if urn == "" {
			urn = meta.URN
		}
		if urn == "" && effectiveSlug != "" {
			urn = fmt.Sprintf("urn:supercargo:hub:contract:%s-%s:v1", effectiveSlug, portName)
		}

		lens := strings.ToLower(strings.TrimSpace(odpsLens))
		if lens == "" {
			lens = strings.ToLower(strings.TrimSpace(meta.Lens))
		}
		if lens == "" && strings.HasSuffix(strings.ToLower(portName), "_reidentified") {
			lens = "reidentified"
		}

		roles := meta.AuthorizedRoles
		if roles == nil {
			roles = []string{}
		}
		approvers := meta.FirstLevelApprovers
		if approvers == nil {
			approvers = []string{}
		}

		sensitivity := meta.Sensitivity
		requiresKMS := lens == "reidentified"
		requiresPAM := requiresKMS || sensitivity == "CONFIDENTIAL" || sensitivity == "RESTRICTED" || len(roles) > 0

		entitlementID := validation.SanitizePAMIdentifier("sc-" + effectiveSlug + "-" + portName)

		return CompiledPAMEntitlement{
			EntitlementID:       entitlementID,
			PortName:            portName,
			PortURN:             urn,
			Lens:                lens,
			Sensitivity:         sensitivity,
			AuthorizedRoles:     roles,
			FirstLevelApprovers: approvers,
			RequiresPAM:         requiresPAM,
			RequiresKMSDecrypt:  requiresKMS,
			TermsPurpose:        meta.TermsPurpose,
			TermsUsage:          meta.TermsUsage,
			TermsLimitations:    meta.TermsLimitations,
		}
	}

	for _, op := range odpsOrdered {
		opURN := op.effectiveContractURN()
		meta, ok := contractsByPort[op.Name]
		if !ok && opURN != "" {
			meta, ok = contractsByURN[opURN]
		}
		entry := buildEntry(op.Name, op.Lens, opURN, meta)
		entitlements[op.Name] = entry
		matchedPorts[op.Name] = true
		if entry.PortURN != "" {
			matchedURNs[entry.PortURN] = true
		}
	}

	for _, filePortName := range contractOrder {
		meta := contractsByPort[filePortName]
		portName := meta.PortName
		if portName == "" {
			portName = filePortName
		}
		if matchedPorts[portName] || matchedPorts[filePortName] {
			continue
		}
		if meta.URN != "" && matchedURNs[meta.URN] {
			continue
		}
		entry := buildEntry(portName, "", "", meta)
		entitlements[portName] = entry
		matchedPorts[portName] = true
		if entry.PortURN != "" {
			matchedURNs[entry.PortURN] = true
		}
	}

	return entitlements, nil
}

func inferLensFromName(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, "_replica"):
		return "replica"
	case strings.HasSuffix(lower, "_event_log"):
		return "event_log"
	case strings.HasSuffix(lower, "_scd2"):
		return "scd2"
	case strings.HasSuffix(lower, "_cdc"):
		return "cdc"
	case strings.HasSuffix(lower, "_reidentified"):
		return "reidentified"
	case strings.HasSuffix(lower, "_v1") || strings.HasSuffix(lower, "@v1"):
		return "bridge"
	default:
		return "replica"
	}
}

// LoadCompiledInputs reads ingress contracts and BigQuery schemas from the lock directory.
func LoadCompiledInputs(lockDir, productSlug string, extras ...ManifestExtras) (map[string]*CompiledInputPort, error) {
	schemasDir := filepath.Join(lockDir, "schemas")
	ingressDir := filepath.Join(lockDir, "ingress")

	inputs := make(map[string]*CompiledInputPort)

	odpsState, err := readAndValidateODPSLock(lockDir, extras...)
	if err != nil {
		return nil, err
	}
	odpsInputs := odpsState.InputsByName

	type ingressContractInfo struct {
		URN        string
		RecordName string
	}
	ingressInfo := make(map[string]ingressContractInfo)
	if entries, err := os.ReadDir(ingressDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || (!strings.HasSuffix(e.Name(), ".contract.yaml") && !strings.HasSuffix(e.Name(), ".yaml")) {
				continue
			}
			portName := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".contract.yaml"), ".yaml")
			cData, err := os.ReadFile(filepath.Join(ingressDir, e.Name()))
			if err == nil {
				var raw struct {
					Meta struct {
						URN       string `yaml:"urn"`
						ID        string `yaml:"id"`
						DataAsset string `yaml:"data_asset"`
					} `yaml:"meta"`
					ID         string `yaml:"id"`
					RecordName string `yaml:"record_name"`
					TableName  string `yaml:"table_name"`
				}
				_ = yaml.Unmarshal(cData, &raw)
				urn := raw.ID
				if urn == "" {
					urn = raw.Meta.URN
				}
				if urn == "" {
					urn = raw.Meta.ID
				}
				recName := raw.RecordName
				if recName == "" {
					recName = raw.TableName
				}
				if recName == "" {
					recName = raw.Meta.DataAsset
				}
				ingressInfo[portName] = ingressContractInfo{
					URN:        urn,
					RecordName: recName,
				}
			}
		}
	}

	schemaFiles := make(map[string]string)
	slugVariants := candidateSlugVariants(productSlug)
	if entries, err := os.ReadDir(schemasDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".schema.json") {
				continue
			}
			base := strings.TrimSuffix(e.Name(), ".schema.json")
			recordName := base
			hasInternalPrefix := false
			for _, sv := range slugVariants {
				prefix := fmt.Sprintf("%s_internal.", sv)
				if strings.HasPrefix(base, prefix) {
					recordName = strings.TrimPrefix(base, prefix)
					hasInternalPrefix = true
					break
				}
			}
			if !hasInternalPrefix && odpsState.DirectTableOutputNames[base] {
				continue
			}
			sBytes, err := os.ReadFile(filepath.Join(schemasDir, e.Name()))
			if err == nil {
				schemaFiles[recordName] = string(sBytes)
				schemaFiles[base] = string(sBytes)
			}
		}
	}

	schemaKeys := make([]string, 0, len(schemaFiles))
	for k := range schemaFiles {
		schemaKeys = append(schemaKeys, k)
	}
	sort.Strings(schemaKeys)

	resolveInputIceberg := func(portName string) resolvedIcebergMetadata {
		if iceMeta, ok := odpsState.ResolvedInputIceberg[portName]; ok {
			return iceMeta
		}
		if len(odpsState.OrderedInputs) == 1 && len(odpsState.ResolvedInputIceberg) == 1 {
			for _, v := range odpsState.ResolvedInputIceberg {
				return v
			}
		}
		return resolvedIcebergMetadata{StorageFormat: "native"}
	}

	if len(ingressInfo) > 0 {
		for portName, info := range ingressInfo {
			recordName := info.RecordName
			if recordName == "" {
				if _, ok := schemaFiles[portName]; ok {
					recordName = portName
				} else {
					for _, rec := range schemaKeys {
						if !strings.Contains(rec, "_internal.") {
							recordName = rec
							break
						}
					}
				}
			}
			if recordName == "" {
				recordName = portName
			}
			schemaJSON := schemaFiles[recordName]
			if schemaJSON == "" {
				schemaJSON = schemaFiles[fmt.Sprintf("%s_internal.%s", productSlug, recordName)]
			}
			if schemaJSON == "" {
				for _, k := range schemaKeys {
					schemaJSON = schemaFiles[k]
					break
				}
			}

			urn := info.URN
			if urn == "" {
				urn = fmt.Sprintf("urn:supercargo:hub:contract:%s-internal-%s:v1", productSlug, portName)
			}

			source := "managed"
			if op, ok := odpsInputs[portName]; ok && op.Source != "" {
				source = op.Source
			}

			iceMeta := resolveInputIceberg(portName)

			mapKey := urn
			if _, exists := inputs[mapKey]; exists {
				return nil, fmt.Errorf("duplicate collision-resistant collection key %q", mapKey)
			}

			inputs[mapKey] = newCompiledInputPort(portName, urn, recordName, source, schemaJSON, iceMeta, odpsState.Location)
		}
	} else if len(schemaFiles) > 0 {
		seen := make(map[string]struct{})
		for recName, schemaJSON := range schemaFiles {
			if strings.Contains(recName, "_internal.") {
				continue
			}
			if _, ok := seen[recName]; ok {
				continue
			}
			seen[recName] = struct{}{}

			urn := fmt.Sprintf("urn:supercargo:hub:contract:%s-internal-%s:v1", productSlug, recName)
			source := "managed"
			if op, ok := odpsInputs[recName]; ok && op.Source != "" {
				source = op.Source
			}

			iceMeta := resolveInputIceberg(recName)

			mapKey := urn
			if _, exists := inputs[mapKey]; exists {
				return nil, fmt.Errorf("duplicate collision-resistant collection key %q", mapKey)
			}

			inputs[mapKey] = newCompiledInputPort(recName, urn, recName, source, schemaJSON, iceMeta, odpsState.Location)
		}
	}

	return inputs, nil
}

// FinOpsResolveOptions configures FinOps label compilation from a product manifest,
// optional ODPS lockfile, sibling workspace team definitions, and Terraform overrides.
type FinOpsResolveOptions struct {
	ManifestPath       string
	LockDir            string
	DomainOverride     string
	CostCenterOverride string
}

// ResolvedFinOps contains deterministic GCP RFC-1035 FinOps attribution labels and resolved fields.
type ResolvedFinOps struct {
	Product    string
	Team       string
	Domain     string
	CostCenter string
	Archetype  string
	SLATier    string
	Labels     map[string]string
	Warnings   []validation.FinOpsDiagnostic
}

type rawManifestFinOpsDoc struct {
	Slug      string `yaml:"slug"`
	URN       string `yaml:"urn"`
	Archetype string `yaml:"archetype"`
	Owner     struct {
		TeamName string `yaml:"team_name"`
	} `yaml:"owner"`
	Meta struct {
		URN       string            `yaml:"urn"`
		Name      string            `yaml:"name"`
		Domain    string            `yaml:"domain"`
		Archetype string            `yaml:"archetype"`
		Labels    map[string]string `yaml:"labels"`
		Owner     struct {
			TeamName string `yaml:"team_name"`
		} `yaml:"owner"`
		FinOps *struct {
			CostCenter string            `yaml:"cost_center"`
			Domain     string            `yaml:"domain"`
			Labels     map[string]string `yaml:"labels"`
		} `yaml:"finops"`
	} `yaml:"meta"`
	SLA struct {
		Tier string `yaml:"tier"`
	} `yaml:"sla"`
}

type odpsFinOpsDoc struct {
	ID   string `yaml:"id"`
	Info struct {
		OwnerTeam string            `yaml:"ownerTeam"`
		Archetype string            `yaml:"archetype"`
		Domain    string            `yaml:"domain"`
		Labels    map[string]string `yaml:"labels"`
	} `yaml:"info"`
	SLA struct {
		Tier string `yaml:"tier"`
	} `yaml:"sla"`
	Team struct {
		Name     string            `yaml:"name"`
		Metadata map[string]string `yaml:"metadata"`
	} `yaml:"team"`
	CustomProperties []struct {
		Property string    `yaml:"property"`
		Value    yaml.Node `yaml:"value"`
	} `yaml:"customProperties"`
}

type odpsFinOpsExtValue struct {
	Domain     string            `yaml:"domain"`
	CostCenter string            `yaml:"cost_center"`
	Labels     map[string]string `yaml:"labels"`
}

var odpsCanonicalSkippedLabels = map[string]bool{
	"sc_product":             true,
	"sc_team":                true,
	"sc_domain":              true,
	"sc_archetype":           true,
	"sc_sla_tier":            true,
	"sc_cost_center":         true,
	"supercargo-source-name": true,
	"supercargo_source_name": true,
	"sc_ca_blast_radius":     true,
	"sc_ce_dependencies":     true,
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func readODPSFinOps(lockDir string) (*odpsFinOpsDoc, *odpsFinOpsExtValue, bool, error) {
	if strings.TrimSpace(lockDir) == "" {
		return nil, nil, false, nil
	}
	absLock, err := filepath.Abs(lockDir)
	if err != nil {
		return nil, nil, false, fmt.Errorf("resolving lock dir %q: %s", ScrubBearerTokens(lockDir), ScrubBearerTokens(err.Error()))
	}
	realLock := absLock
	if evalLock, err := filepath.EvalSymlinks(absLock); err == nil {
		realLock = evalLock
	}

	odpsPath := filepath.Join(absLock, "dataproduct.odps.yaml")
	if _, err := os.Lstat(odpsPath); err != nil {
		if os.IsNotExist(err) {
			return nil, nil, false, nil
		}
		return nil, nil, false, fmt.Errorf("stat ODPS lockfile %q: %s", ScrubBearerTokens(odpsPath), ScrubBearerTokens(err.Error()))
	}

	realODPS, err := filepath.EvalSymlinks(odpsPath)
	if err != nil {
		return nil, nil, false, fmt.Errorf("resolving ODPS lockfile %q: %s", ScrubBearerTokens(odpsPath), ScrubBearerTokens(err.Error()))
	}
	rel, err := filepath.Rel(realLock, realODPS)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, nil, false, fmt.Errorf("[E_LOCKFILE_PATH_TRAVERSAL] ODPS lockfile %q escapes lock directory %q", ScrubBearerTokens(odpsPath), ScrubBearerTokens(realLock))
	}

	data, err := os.ReadFile(realODPS)
	if err != nil {
		return nil, nil, false, fmt.Errorf("reading ODPS lockfile %q: %s", ScrubBearerTokens(odpsPath), ScrubBearerTokens(err.Error()))
	}

	var doc odpsFinOpsDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, false, fmt.Errorf("parsing ODPS lockfile %q: %s", ScrubBearerTokens(odpsPath), ScrubBearerTokens(err.Error()))
	}

	var ext *odpsFinOpsExtValue
	for _, prop := range doc.CustomProperties {
		if prop.Property == "x-sc-finops" && prop.Value.Kind != 0 {
			var parsed odpsFinOpsExtValue
			if err := prop.Value.Decode(&parsed); err != nil {
				return nil, nil, false, fmt.Errorf("parsing x-sc-finops in %q: %s", ScrubBearerTokens(odpsPath), ScrubBearerTokens(err.Error()))
			}
			ext = &parsed
			break
		}
	}

	return &doc, ext, true, nil
}

func hasWorkspaceMarker(dir string) bool {
	for _, marker := range []string{"supercargo.workspace.yaml", "supercargo.workspace.yml", ".git"} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	return false
}

type discoveredTeamDoc struct {
	Name     string            `yaml:"name"`
	Metadata map[string]string `yaml:"metadata"`
}

func findWorkspaceRoot(manifestDir string) string {
	absDir, err := filepath.Abs(manifestDir)
	if err != nil {
		return manifestDir
	}
	curr := absDir
	if info, err := os.Stat(curr); err == nil && !info.IsDir() {
		curr = filepath.Dir(curr)
	}
	for {
		if hasWorkspaceMarker(curr) {
			return curr
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			break
		}
		curr = parent
	}
	return absDir
}

func discoverTeamsInRoot(rootDir string) (map[string]*discoveredTeamDoc, error) {
	teams := make(map[string]*discoveredTeamDoc)
	if strings.TrimSpace(rootDir) == "" {
		return teams, nil
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("resolving absolute root %q: %s", ScrubBearerTokens(rootDir), ScrubBearerTokens(err.Error()))
	}
	realRoot := absRoot
	if evalRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		realRoot = evalRoot
	}

	checkContained := func(candidate string) (string, error) {
		realPath, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return "", fmt.Errorf("resolving team path %q: %s", ScrubBearerTokens(candidate), ScrubBearerTokens(err.Error()))
		}
		rel, err := filepath.Rel(realRoot, realPath)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return "", fmt.Errorf("[E_TEAM_PATH_TRAVERSAL] team file %q escapes workspace root %q", ScrubBearerTokens(candidate), ScrubBearerTokens(realRoot))
		}
		return realPath, nil
	}

	teamsSubdir := filepath.Join(absRoot, "teams")
	if linfo, err := os.Lstat(teamsSubdir); err == nil && linfo.Mode()&os.ModeSymlink != 0 {
		if _, err := checkContained(teamsSubdir); err != nil {
			return nil, err
		}
	}

	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := d.Name()
		if d.IsDir() {
			if name != "." && name != ".." && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}

		parentBase := filepath.Base(filepath.Dir(path))
		isInTeamsDir := parentBase == "teams" && (strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml"))
		isTeamSuffix := strings.HasSuffix(name, ".team.yaml") || strings.HasSuffix(name, ".team.yml") ||
			strings.HasSuffix(name, ".team.sc.yaml") || strings.HasSuffix(name, ".team.sc.yml")
		if !isInTeamsDir && !isTeamSuffix {
			return nil
		}

		realPath, err := checkContained(path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(realPath)
		if err != nil {
			return fmt.Errorf("reading team file %q: %s", ScrubBearerTokens(path), ScrubBearerTokens(err.Error()))
		}
		var doc discoveredTeamDoc
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("parsing team file %q: %s", ScrubBearerTokens(path), ScrubBearerTokens(err.Error()))
		}
		teamName := strings.TrimSpace(doc.Name)
		if teamName == "" {
			return fmt.Errorf("[ERR_INVALID_ARGUMENT] team file %q is missing required 'name' field", ScrubBearerTokens(path))
		}
		doc.Name = teamName
		teams[teamName] = &doc
		return nil
	})
	if err != nil {
		return nil, err
	}
	return teams, nil
}

func lookupDiscoveredTeam(teams map[string]*discoveredTeamDoc, ownerTeam string) *discoveredTeamDoc {
	trimmed := strings.TrimSpace(ownerTeam)
	if len(teams) == 0 || trimmed == "" {
		return nil
	}
	if t, ok := teams[trimmed]; ok && t != nil {
		return t
	}
	keys := make([]string, 0, len(teams))
	for k := range teams {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.EqualFold(strings.TrimSpace(k), trimmed) && teams[k] != nil {
			return teams[k]
		}
	}
	for _, k := range keys {
		if t := teams[k]; t != nil && strings.EqualFold(strings.TrimSpace(t.Name), trimmed) {
			return t
		}
	}
	return nil
}

func isSystemTempOrRootDir(dir string) bool {
	clean := filepath.Clean(dir)
	if clean == "/" || clean == "." {
		return true
	}
	if eval, err := filepath.EvalSymlinks(clean); err == nil {
		clean = eval
	}
	tmp := filepath.Clean(os.TempDir())
	if evalTmp, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = evalTmp
	}
	return clean == tmp || clean == "/tmp" || clean == "/private/tmp" || clean == "/var" || clean == "/private/var"
}

func isTeamFileName(name string) bool {
	return strings.HasSuffix(name, ".team.yaml") || strings.HasSuffix(name, ".team.yml") ||
		strings.HasSuffix(name, ".team.sc.yaml") || strings.HasSuffix(name, ".team.sc.yml")
}

func loadContainedTeamFile(realRoot, candidate string) (*discoveredTeamDoc, error) {
	realPath, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return nil, fmt.Errorf("resolving team path %q: %s", ScrubBearerTokens(candidate), ScrubBearerTokens(err.Error()))
	}
	rel, err := filepath.Rel(realRoot, realPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, fmt.Errorf("[E_TEAM_PATH_TRAVERSAL] team file %q escapes workspace root %q", ScrubBearerTokens(candidate), ScrubBearerTokens(realRoot))
	}
	data, err := os.ReadFile(realPath)
	if err != nil {
		return nil, fmt.Errorf("reading team file %q: %s", ScrubBearerTokens(candidate), ScrubBearerTokens(err.Error()))
	}
	var doc discoveredTeamDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing team file %q: %s", ScrubBearerTokens(candidate), ScrubBearerTokens(err.Error()))
	}
	teamName := strings.TrimSpace(doc.Name)
	if teamName == "" {
		return nil, fmt.Errorf("[ERR_INVALID_ARGUMENT] team file %q is missing required 'name' field", ScrubBearerTokens(candidate))
	}
	doc.Name = teamName
	return &doc, nil
}

// discoverTeamsShallow scans only rootDir/teams/*.y(a)ml and rootDir/*.team(.sc).y(a)ml without recursing
// into unrelated sibling directories, enforcing RC-01 symlink containment against rootDir.
func discoverTeamsShallow(rootDir string) (map[string]*discoveredTeamDoc, error) {
	teams := make(map[string]*discoveredTeamDoc)
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("resolving absolute root %q: %s", ScrubBearerTokens(rootDir), ScrubBearerTokens(err.Error()))
	}
	realRoot := absRoot
	if evalRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		realRoot = evalRoot
	}

	if entries, err := os.ReadDir(absRoot); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !isTeamFileName(entry.Name()) {
				continue
			}
			doc, err := loadContainedTeamFile(realRoot, filepath.Join(absRoot, entry.Name()))
			if err != nil {
				return nil, err
			}
			teams[doc.Name] = doc
		}
	}

	teamsSubdir := filepath.Join(absRoot, "teams")
	if linfo, err := os.Lstat(teamsSubdir); err == nil {
		if linfo.Mode()&os.ModeSymlink != 0 {
			realSub, evalErr := filepath.EvalSymlinks(teamsSubdir)
			if evalErr != nil {
				return nil, fmt.Errorf("resolving team path %q: %s", ScrubBearerTokens(teamsSubdir), ScrubBearerTokens(evalErr.Error()))
			}
			rel, relErr := filepath.Rel(realRoot, realSub)
			if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				return nil, fmt.Errorf("[E_TEAM_PATH_TRAVERSAL] team file %q escapes workspace root %q", ScrubBearerTokens(teamsSubdir), ScrubBearerTokens(realRoot))
			}
		}
		if entries, err := os.ReadDir(teamsSubdir); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				name := entry.Name()
				if !strings.HasSuffix(name, ".yaml") && !strings.HasSuffix(name, ".yml") {
					continue
				}
				doc, err := loadContainedTeamFile(realRoot, filepath.Join(teamsSubdir, name))
				if err != nil {
					return nil, err
				}
				teams[doc.Name] = doc
			}
		}
	}

	return teams, nil
}

func discoverTeamMetadataFallback(manifestPath, teamSlug string) (map[string]string, error) {
	if strings.TrimSpace(manifestPath) == "" || strings.TrimSpace(teamSlug) == "" {
		return nil, nil
	}
	manifestDir := filepath.Dir(manifestPath)
	wsRoot := findWorkspaceRoot(manifestDir)
	teams, err := discoverTeamsInRoot(wsRoot)
	if err != nil {
		return nil, errors.New(ScrubBearerTokens(err.Error()))
	}
	if t := lookupDiscoveredTeam(teams, teamSlug); t != nil {
		return validation.SanitizeTeamMetadata(t.Metadata), nil
	}

	// If no explicit workspace marker was found by findWorkspaceRoot, check up to 3 ancestor levels
	// (stopping before system temp / root directories) for a sibling teams/ or *.team*.yaml layout.
	if !hasWorkspaceMarker(wsRoot) {
		curr := wsRoot
		for i := 0; i < 3; i++ {
			parent := filepath.Dir(curr)
			if parent == curr || isSystemTempOrRootDir(parent) {
				break
			}
			curr = parent
			ancTeams, ancErr := discoverTeamsShallow(curr)
			if ancErr != nil {
				return nil, errors.New(ScrubBearerTokens(ancErr.Error()))
			}
			if t := lookupDiscoveredTeam(ancTeams, teamSlug); t != nil {
				return validation.SanitizeTeamMetadata(t.Metadata), nil
			}
			if hasWorkspaceMarker(curr) {
				break
			}
		}
	}

	return nil, nil
}

// ResolveFinOpsLabels compiles canonical GCP RFC-1035 FinOps attribution labels from a ProductManifest,
// optional raw YAML manifest, compiled ODPS lockfile, sibling workspace team YAML files, and HCL overrides.
func ResolveFinOpsLabels(m *hubv1.ProductManifest, opts FinOpsResolveOptions) (ResolvedFinOps, error) {
	var rawDoc rawManifestFinOpsDoc
	hasRaw := false
	if strings.TrimSpace(opts.ManifestPath) != "" {
		if data, err := os.ReadFile(opts.ManifestPath); err == nil {
			if err := yaml.Unmarshal(data, &rawDoc); err == nil {
				hasRaw = true
			}
		}
	}

	var productSlug, teamSlug, domain, finopsDomain, costCenter, archetype, slaTier string
	var manifestLabels, customFinOpsLabels map[string]string

	if hasRaw {
		productSlug = strings.TrimSpace(rawDoc.Slug)
		if productSlug == "" {
			urn := strings.TrimSpace(rawDoc.Meta.URN)
			if urn == "" {
				urn = strings.TrimSpace(rawDoc.URN)
			}
			if urn != "" {
				productSlug = ExtractProductSlugFromURN(urn)
			}
		}
		if productSlug == "" {
			productSlug = deriveAuthoringProductSlug(opts.ManifestPath, map[string]any{}, map[string]any{"name": rawDoc.Meta.Name}, "")
		}
		teamSlug = strings.TrimSpace(rawDoc.Meta.Owner.TeamName)
		if teamSlug == "" {
			teamSlug = strings.TrimSpace(rawDoc.Owner.TeamName)
		}
		domain = strings.TrimSpace(rawDoc.Meta.Domain)
		// Prefer meta.archetype over top-level archetype.
		archetype = strings.TrimSpace(rawDoc.Meta.Archetype)
		if archetype == "" {
			archetype = strings.TrimSpace(rawDoc.Archetype)
		}
		slaTier = strings.TrimSpace(rawDoc.SLA.Tier)
		manifestLabels = cloneStringMap(rawDoc.Meta.Labels)
		if rawDoc.Meta.FinOps != nil {
			finopsDomain = strings.TrimSpace(rawDoc.Meta.FinOps.Domain)
			costCenter = strings.TrimSpace(rawDoc.Meta.FinOps.CostCenter)
			customFinOpsLabels = cloneStringMap(rawDoc.Meta.FinOps.Labels)
		}
	}

	if m != nil {
		if m.Meta != nil {
			if productSlug == "" && strings.TrimSpace(m.Meta.Urn) != "" {
				productSlug = ExtractProductSlugFromURN(m.Meta.Urn)
			}
			if teamSlug == "" && m.Meta.Owner != nil {
				teamSlug = strings.TrimSpace(m.Meta.Owner.TeamName)
			}
			if domain == "" {
				domain = strings.TrimSpace(m.Meta.Domain)
			}
			if m.Meta.Archetype != hubv1.ProductArchetype_PRODUCT_ARCHETYPE_UNSPECIFIED {
				archetype = m.Meta.Archetype.String()
			}
			if len(m.Meta.Labels) > 0 {
				if manifestLabels == nil {
					manifestLabels = make(map[string]string, len(m.Meta.Labels))
				}
				for k, v := range m.Meta.Labels {
					manifestLabels[k] = v
				}
			}
			if m.Meta.Finops != nil {
				if finopsDomain == "" {
					finopsDomain = strings.TrimSpace(m.Meta.Finops.Domain)
				}
				if costCenter == "" {
					costCenter = strings.TrimSpace(m.Meta.Finops.CostCenter)
				}
				if len(m.Meta.Finops.Labels) > 0 {
					if customFinOpsLabels == nil {
						customFinOpsLabels = make(map[string]string, len(m.Meta.Finops.Labels))
					}
					for k, v := range m.Meta.Finops.Labels {
						customFinOpsLabels[k] = v
					}
				}
			}
		}
		if m.Sla != nil && m.Sla.Tier != hubv1.SLATier_SLA_TIER_UNSPECIFIED {
			slaTier = m.Sla.Tier.String()
		}
	}

	effectiveLockDir := strings.TrimSpace(opts.LockDir)
	if effectiveLockDir == "" && strings.TrimSpace(opts.ManifestPath) != "" {
		if discovered, found, _ := DiscoverLockDir(opts.ManifestPath, productSlug, ""); found {
			effectiveLockDir = discovered
		}
	}

	var teamMeta map[string]string
	odpsDoc, odpsExt, odpsFound, err := readODPSFinOps(effectiveLockDir)
	if err != nil {
		return ResolvedFinOps{}, err
	}
	if odpsFound && odpsDoc != nil {
		if productSlug == "" && strings.TrimSpace(odpsDoc.ID) != "" {
			productSlug = ExtractProductSlugFromURN(odpsDoc.ID)
		}
		if teamSlug == "" {
			teamSlug = strings.TrimSpace(odpsDoc.Team.Name)
			if teamSlug == "" {
				teamSlug = strings.TrimSpace(odpsDoc.Info.OwnerTeam)
			}
		}
		if archetype == "" {
			archetype = strings.TrimSpace(odpsDoc.Info.Archetype)
		}
		if slaTier == "" {
			slaTier = strings.TrimSpace(odpsDoc.SLA.Tier)
		}
		teamMeta = validation.SanitizeTeamMetadata(odpsDoc.Team.Metadata)

		odpsDomain := strings.TrimSpace(odpsDoc.Info.Domain)
		if odpsExt != nil && strings.TrimSpace(odpsExt.Domain) != "" {
			odpsDomain = strings.TrimSpace(odpsExt.Domain)
		}
		if odpsDomain != "" && !strings.EqualFold(odpsDomain, "unspecified") {
			if teamMeta == nil {
				teamMeta = make(map[string]string, 2)
			}
			if strings.TrimSpace(teamMeta["domain"]) == "" {
				teamMeta["domain"] = odpsDomain
			}
		}

		var odpsCC string
		if odpsExt != nil {
			odpsCC = strings.TrimSpace(odpsExt.CostCenter)
		}
		if odpsCC == "" && odpsExt != nil {
			odpsCC = strings.TrimSpace(odpsExt.Labels["sc_cost_center"])
		}
		if odpsCC == "" {
			odpsCC = strings.TrimSpace(odpsDoc.Info.Labels["sc_cost_center"])
		}
		if odpsCC != "" {
			if teamMeta == nil {
				teamMeta = make(map[string]string, 2)
			}
			if strings.TrimSpace(teamMeta["cost_center"]) == "" {
				teamMeta["cost_center"] = odpsCC
			}
		}

		mergeODPSCustomLabels := func(src map[string]string) {
			if len(src) == 0 {
				return
			}
			for k, v := range src {
				lowerK := strings.ToLower(strings.TrimSpace(k))
				if odpsCanonicalSkippedLabels[lowerK] {
					continue
				}
				if customFinOpsLabels == nil {
					customFinOpsLabels = make(map[string]string, len(src))
				}
				if _, exists := customFinOpsLabels[k]; !exists {
					customFinOpsLabels[k] = v
				}
			}
		}
		if odpsExt != nil {
			mergeODPSCustomLabels(odpsExt.Labels)
		}
		mergeODPSCustomLabels(odpsDoc.Info.Labels)
	}

	// Pre-build team discovery fallback (RC-04 / RC-01) when ODPS is absent or lacks team metadata.
	if strings.TrimSpace(opts.ManifestPath) != "" && teamSlug != "" &&
		(!odpsFound || strings.TrimSpace(teamMeta["domain"]) == "" || strings.TrimSpace(teamMeta["cost_center"]) == "") {
		discoveredMeta, err := discoverTeamMetadataFallback(opts.ManifestPath, teamSlug)
		if err != nil {
			return ResolvedFinOps{}, err
		}
		if len(discoveredMeta) > 0 {
			if teamMeta == nil {
				teamMeta = discoveredMeta
			} else {
				for k, v := range discoveredMeta {
					if strings.TrimSpace(teamMeta[k]) == "" {
						teamMeta[k] = v
					}
				}
			}
		}
	}

	// Optional data source overrides flow directly into Go CompileFinOpsLabels (zero HCL normalization drift).
	if strings.TrimSpace(opts.DomainOverride) != "" {
		domain = opts.DomainOverride
	}
	if strings.TrimSpace(opts.CostCenterOverride) != "" {
		costCenter = opts.CostCenterOverride
	}

	input := validation.FinOpsLabelInput{
		ProductSlug:        productSlug,
		TeamSlug:           teamSlug,
		Domain:             domain,
		FinOpsDomain:       finopsDomain,
		CostCenter:         costCenter,
		Archetype:          archetype,
		SLATier:            slaTier,
		TeamMetadata:       teamMeta,
		ManifestLabels:     manifestLabels,
		CustomFinOpsLabels: customFinOpsLabels,
	}

	compiled, err := validation.CompileFinOpsLabels(input, validation.WithExcludeTopologyCounts(true))
	if err != nil {
		return ResolvedFinOps{}, errors.New(validation.ScrubFinOpsError(err.Error()))
	}

	return ResolvedFinOps{
		Product:    compiled.Product,
		Team:       compiled.Team,
		Domain:     compiled.Domain,
		CostCenter: compiled.CostCenter,
		Archetype:  compiled.Archetype,
		SLATier:    compiled.SLATier,
		Labels:     compiled.Labels,
		Warnings:   compiled.Warnings,
	}, nil
}
