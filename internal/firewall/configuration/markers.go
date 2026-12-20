package configuration

import "snail_tool/internal/storage"

var (
	TableMarkers             = storage.ConfigMarker("NFTABLES", "")
	AccessMarkers            = storage.ConfigMarker("FIREWALL RULES", "FIREWALL RULES")
	ForwardMarkers           = storage.ConfigMarker("FORWARD RULES", "FORWARD RULES")
	BridgeMarkers            = storage.ConfigMarker("DOCKER FORWARD", "DOCKER FORWARD")
	MappingMarkers           = storage.ConfigMarker("PORT MAPPINGS", "PORT MAPPINGS")
	PingMarkers              = storage.ConfigMarker("PING", "PING")
	LegacySSHMarkers         = storage.CommentMarker("#", "SSH PORTS")
	ManagedBegin, ManagedEnd = TableMarkers.Pair()
)

// Keep ownership detection, regeneration and cleanup on the same set of blocks.
func ManagedBlocks() []storage.BlockMarker {
	return []storage.BlockMarker{TableMarkers, AccessMarkers, ForwardMarkers, BridgeMarkers, MappingMarkers, PingMarkers, LegacySSHMarkers}
}

func NormalizeMarkers(content string) (string, error) {
	for _, m := range ManagedBlocks() {
		next, err := m.Normalize(content)
		if err != nil {
			return "", err
		}
		content = next
	}
	return content, nil
}
