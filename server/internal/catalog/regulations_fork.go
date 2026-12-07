package catalog

// RegulationsJSON holds the regulation registers (catalog/regulations) by id: each one's version, jurisdiction,
// domain, as-of date and rows. Empty when the catalog has not been built; {} when no register exists.
func RegulationsJSON() []byte { return read("regulations.json") }

// SquadRegulationsJSON maps a squad template id to the register ids it requires. Empty when the catalog has not been
// built; {} when no squad requires a register.
func SquadRegulationsJSON() []byte { return read("squad-regulations.json") }
