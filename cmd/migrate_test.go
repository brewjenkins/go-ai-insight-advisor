package cmd

import "testing"

func TestMigrateCommandRegistered(t *testing.T) {
	sub, _, err := rootCmd.Find([]string{"migrate"})
	if err != nil || sub == nil || sub.Name() != "migrate" {
		t.Fatalf("migrate command not registered on rootCmd: sub=%v err=%v", sub, err)
	}

	for _, name := range []string{"up", "down", "status"} {
		found, _, err := sub.Find([]string{name})
		if err != nil || found == nil || found.Name() != name {
			t.Fatalf("migrate %s subcommand missing: found=%v err=%v", name, found, err)
		}
	}
}
