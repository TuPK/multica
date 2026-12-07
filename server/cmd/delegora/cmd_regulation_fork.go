package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/TuPK/multica/server/internal/cli"
)

// `delegora regulation show` reads the rules of a regulation register on a day, or one row with the rows it
// replaces. Work cites a row as <code>@<version>, the version of the register it was read from (profession packs,
// spec 4.3).
var regulationCmd = &cobra.Command{
	Use:   "regulation",
	Short: "Read the regulation registers a workspace's packs rely on",
	Long: `A regulation register holds the rules of one domain, each row with its legal basis and the days it holds.
The server answers only while the profession_packs flag is on.

  delegora regulation show vn_household_tax --at 2026-12-31
  delegora regulation show vn_household_tax --row HKD-012 --output json`,
}

var regulationShowCmd = &cobra.Command{
	Use:   "show <id>",
	Short: "Show the rows of a register on a day, or one row",
	Args:  cobra.ExactArgs(1),
	RunE:  runRegulationShow,
}

// regulationShowFlags are the flags of `regulation show`, shared with the tests that build their own command.
func regulationShowFlags(cmd *cobra.Command) {
	cmd.Flags().String("at", "", "the day to read, YYYY-MM-DD (default: today in the workspace's zone)")
	cmd.Flags().String("row", "", "show this row code instead of the rows of the register")
	cmd.Flags().String("output", "table", "output format: table or json")
}

func init() {
	regulationShowFlags(regulationShowCmd)
	regulationCmd.AddCommand(regulationShowCmd)
}

// regulationRowDoc is one row as the API returns it (api regulation_fork.go).
type regulationRowDoc struct {
	ID    string          `json:"id"`
	Topic string          `json:"topic"`
	Key   *string         `json:"key"`
	Text  string          `json:"text"`
	Value json.RawMessage `json:"value"`
	Basis []struct {
		Doc     string `json:"doc"`
		Article string `json:"article"`
		URL     string `json:"url"`
	} `json:"basis"`
	EffectiveFrom string   `json:"effective_from"`
	EffectiveTo   *string  `json:"effective_to"`
	ChangedIn     string   `json:"changed_in"`
	Status        string   `json:"status"`
	Supersedes    []string `json:"supersedes"`
}

type regulationDoc struct {
	ID      string             `json:"id"`
	Version string             `json:"version"`
	AsOf    string             `json:"as_of"`
	At      string             `json:"at"`
	Rows    []regulationRowDoc `json:"rows"`
}

type regulationRowDetailDoc struct {
	Row        regulationRowDoc   `json:"row"`
	Superseded []regulationRowDoc `json:"superseded"`
}

func runRegulationShow(cmd *cobra.Command, args []string) error {
	at, _ := cmd.Flags().GetString("at")
	row, _ := cmd.Flags().GetString("row")
	output, _ := cmd.Flags().GetString("output")
	if output != "table" && output != "json" {
		return fmt.Errorf("--output must be table or json, got %q", output)
	}
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()

	id := url.PathEscape(args[0])
	if row != "" {
		path := fmt.Sprintf("/api/regulations/%s/rows/%s", id, url.PathEscape(row))
		var doc regulationRowDetailDoc
		if err := client.GetJSON(ctx, path, &doc); err != nil {
			return fmt.Errorf("show regulation row: %w", err)
		}
		if output == "json" {
			return cli.PrintJSON(os.Stdout, doc)
		}
		printRegulationRow(doc)
		return nil
	}

	path := "/api/regulations/" + id
	if at != "" {
		path += "?at=" + url.QueryEscape(at)
	}
	var doc regulationDoc
	if err := client.GetJSON(ctx, path, &doc); err != nil {
		return fmt.Errorf("show regulation: %w", err)
	}
	if output == "json" {
		return cli.PrintJSON(os.Stdout, doc)
	}
	printRegulationRows(doc)
	return nil
}

func printRegulationRows(doc regulationDoc) {
	fmt.Fprintf(os.Stdout, "%s %s (as of %s), rows at %s\n", doc.ID, doc.Version, doc.AsOf, doc.At)
	rows := make([][]string, 0, len(doc.Rows))
	for _, row := range doc.Rows {
		rows = append(rows, []string{row.ID, regulationValueText(row.Value), regulationPeriodText(row), regulationBasisText(row)})
	}
	cli.PrintTable(os.Stdout, []string{"CODE", "VALUE", "EFFECTIVE", "BASIS"}, rows)
}

func printRegulationRow(doc regulationRowDetailDoc) {
	row := doc.Row
	fmt.Fprintf(os.Stdout, "%s  %s\n", row.ID, row.Text)
	fmt.Fprintf(os.Stdout, "value:      %s\n", regulationValueText(row.Value))
	fmt.Fprintf(os.Stdout, "effective:  %s\n", regulationPeriodText(row))
	fmt.Fprintf(os.Stdout, "basis:      %s\n", regulationBasisText(row))
	fmt.Fprintf(os.Stdout, "status:     %s (changed in %s)\n", row.Status, row.ChangedIn)
	for _, old := range doc.Superseded {
		fmt.Fprintf(os.Stdout, "replaces:   %s  %s (%s)\n", old.ID, old.Text, regulationPeriodText(old))
	}
}

// regulationValueText reads the value object: an amount with its unit, or the type when there is no amount.
func regulationValueText(raw json.RawMessage) string {
	var v struct {
		Type   string   `json:"type"`
		Amount *float64 `json:"amount"`
		Unit   string   `json:"unit"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil || v.Type == "" {
		return "-"
	}
	if v.Amount == nil {
		return v.Type
	}
	return strings.TrimSpace(fmt.Sprintf("%g %s", *v.Amount, v.Unit))
}

func regulationPeriodText(row regulationRowDoc) string {
	to := "open"
	if row.EffectiveTo != nil {
		to = *row.EffectiveTo
	}
	return row.EffectiveFrom + " to " + to
}

func regulationBasisText(row regulationRowDoc) string {
	parts := make([]string, 0, len(row.Basis))
	for _, b := range row.Basis {
		part := b.Doc
		if b.Article != "" {
			part += ", art. " + b.Article
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, "; ")
}
