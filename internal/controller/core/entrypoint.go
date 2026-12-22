// SPDX-License-Identifier: MIT
package core

// resolveEntrypoint returns the command and args from the CR. When both are empty the container runs the
// image's own entrypoint and command. That is what the old rstudio/* images did anyway (tini -- startup.sh),
// and it is the only thing that works on the posit/* images, which no longer ship tini.
func resolveEntrypoint(command, args []string) ([]string, []string) {
	return command, args
}
