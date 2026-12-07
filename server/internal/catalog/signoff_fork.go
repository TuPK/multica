package catalog

// SquadSignoffJSON maps a squad template id to the credential kind its finished work needs (profession packs, spec 7.2).
// Empty when the catalog has not been built; {} when no squad signs off.
func SquadSignoffJSON() []byte { return read("squad-signoff.json") }
