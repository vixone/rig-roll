package hub

import (
	"fmt"

	"rigroll/internal/factory"
)

// fitCap raises a new team's cap so that its members can reach their highest
// numbers of copies. A cap the folder's earlier team saved stays. It returns
// what the owner should know, or "".
func fitCap(f *factory.Factory) string {
	need := factory.CapFor(f.Def())
	if need <= factory.DefaultTeamCap {
		return ""
	}
	if has := f.Config().TeamCap; has != nil {
		if *has == 0 || *has >= need {
			return ""
		}
		return fmt.Sprintf("This folder's earlier team keeps its cap of %d copies, so not every member can reach its highest. Raise the team cap in Settings, Members, under Scaling.", *has)
	}
	if err := f.PatchConfig(factory.ConfigPatch{TeamCap: &need}); err != nil {
		return fmt.Sprintf("The team cap could not be raised to %d copies: %v. Raise it in Settings, Members, under Scaling.", need, err)
	}
	return ""
}
