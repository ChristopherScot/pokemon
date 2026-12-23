package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

func baseURL() string {
	if u := strings.TrimSpace(os.Getenv("POKEDEX_URL")); u != "" {
		return u
	}
	return battleclient.DefaultAPI
}

func client() (*api.Client, error) {
	// api.New configures timeouts and retries for the generated client.
	return api.New(baseURL(), "pokedex-cli")
}

func withTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

func pokemonCmd() *cobra.Command {
	var typ string
	var limit int

	cmd := &cobra.Command{
		Use:   "pokemon",
		Short: "list Pokémon, optionally filtered by type",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			c, err := client()
			if err != nil {
				return err
			}
			ctx, cancel := withTimeout()
			defer cancel()

			params := api.ListPokemonParams{}
			if typ != "" {
				params.Type = api.NewOptString(typ)
			}

			// --limit caps the total across pages. The API would reject
			// --limit 60 as a page size, so use its default and count here.
			var shown []api.Pokemon
			for mon, err := range c.ListPokemonIter(ctx, params) {
				if err != nil {
					return fmt.Errorf("listing pokemon: %w", err)
				}
				shown = append(shown, mon)
				if limit > 0 && len(shown) >= limit {
					break
				}
			}
			if len(shown) == 0 {
				fmt.Printf("no pokemon match type %q\n", typ)
				return nil
			}

			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "#\tNAME\tTYPES")
			for _, p := range shown {
				fmt.Fprintf(w, "%d\t%s\t%s\n", p.ID, p.Name, strings.Join(p.Types, ", "))
			}
			w.Flush()
			fmt.Printf("\n%d pokemon\n", len(shown))
			return nil
		},
	}
	cmd.Flags().StringVar(&typ, "type", "", "show only Pokémon of this type, such as fire")
	cmd.Flags().IntVar(&limit, "limit", 0, "print at most this many (0 = all)")
	_ = cmd.RegisterFlagCompletionFunc("type", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		names, err := typeNames()
		if err != nil {
			return nil, cobra.ShellCompDirectiveError
		}
		return names, cobra.ShellCompDirectiveNoFileComp
	})
	return cmd
}

func showCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show <name>",
		Short: "show details for one Pokémon",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			c, err := client()
			if err != nil {
				return err
			}
			ctx, cancel := withTimeout()
			defer cancel()

			res, err := c.GetPokemon(ctx, api.GetPokemonParams{Name: strings.ToLower(args[0])})
			if err != nil {
				return fmt.Errorf("fetching %s: %w", args[0], err)
			}
			switch v := res.(type) {
			case *api.Pokemon:
				printCard(*v)
				return nil
			case *api.Error:
				return fmt.Errorf("%s", v.Message)
			default:
				return fmt.Errorf("unexpected response %T", res)
			}
		},
	}
	cmd.ValidArgsFunction = makeCompleter(pokemonNames)
	return cmd
}

func typesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "types",
		Short: "count Pokémon by type",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			c, err := client()
			if err != nil {
				return err
			}
			ctx, cancel := withTimeout()
			defer cancel()

			list, err := c.ListTypes(ctx)
			if err != nil {
				return fmt.Errorf("listing types: %w", err)
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "TYPE\tPOKEMON")
			for _, t := range list.Types {
				fmt.Fprintf(w, "%s\t%d\n", t.Name, t.Count)
			}
			return w.Flush()
		},
	}
}

func printCard(p api.Pokemon) {
	fmt.Printf("\n  #%03d  %s\n", p.ID, strings.ToUpper(p.Name))
	fmt.Printf("  %s\n\n", strings.Join(p.Types, " / "))
	fmt.Printf("  height  %.1f m\n", float64(p.Height)/10)
	fmt.Printf("  weight  %.1f kg\n", float64(p.Weight)/10)
	fmt.Printf("  sprite  %s\n", p.Sprite)

	if len(p.Moves) == 0 {
		fmt.Println()
		return
	}
	fmt.Println("\n  moves")
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	for _, m := range p.Moves {
		power := fmt.Sprintf("%d", m.Power)
		if m.Power == 0 {
			// Status moves have no attack power.
			power = "-"
		}
		fmt.Fprintf(w, "  \t%s\t%s\t%s\n", m.Name, m.Type, power)
	}
	w.Flush()
	fmt.Println()
}

func pokemonNames() ([]string, error) {
	c, err := client()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var names []string
	for mon, err := range c.ListPokemonIter(ctx, api.ListPokemonParams{}) {
		if err != nil {
			return nil, err
		}
		names = append(names, mon.Name)
	}
	sort.Strings(names)
	return names, nil
}

func typeNames() ([]string, error) {
	c, err := client()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	list, err := c.ListTypes(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(list.Types))
	for _, t := range list.Types {
		names = append(names, t.Name)
	}
	sort.Strings(names)
	return names, nil
}
