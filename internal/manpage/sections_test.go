package manpage

import (
	"reflect"
	"strings"
	"testing"
)

const lsPage = `LS(1)                            User Commands                            LS(1)

NAME
       ls - list directory contents

SYNOPSIS
       ls [OPTION]... [FILE]...

DESCRIPTION
       List information about the FILEs.

       -a, --all
              do not ignore entries starting with .

   Exit status:
       0      if OK,

NOTES
       first note

SEE ALSO
       dir(1)

NOTES
       second note

GNU coreutils 9.7                  June 2025                              LS(1)`

func TestSections(t *testing.T) {
	names := SectionNames(lsPage)
	if want := []string{"NAME", "SYNOPSIS", "DESCRIPTION", "NOTES", "SEE ALSO"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("names %v, want %v", names, want)
	}
	got, ok := FindSection(lsPage, " description ")
	if !ok || !strings.HasPrefix(got, "DESCRIPTION\n       List information") ||
		!strings.Contains(got, "   Exit status:") || strings.Contains(got, "NOTES") {
		t.Fatalf("DESCRIPTION = %q (%v)", got, ok)
	}
	got, _ = FindSection(lsPage, "SEE ALSO")
	if got != "SEE ALSO\n       dir(1)" {
		t.Fatalf("SEE ALSO = %q (footer must not be included)", got)
	}
	got, _ = FindSection(lsPage, "notes")
	if got != "NOTES\n       first note\n\nNOTES\n       second note" {
		t.Fatalf("NOTES = %q", got)
	}
	if _, ok := FindSection(lsPage, "OPTIONS"); ok {
		t.Fatal("found a section that isn't there")
	}
}
