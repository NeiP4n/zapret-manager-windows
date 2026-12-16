package app

import (
	"reflect"
	"testing"
)

func TestIconDesignPersistence(t *testing.T) {
	useUIModeTestBase(t)
	id := "custom-0123456789abcdef"
	want := IconDesign{Background: []string{"#49362e", "#26211f"}, Ink: []string{"#efa383"}, Letter: "Z"}
	if err := SaveIconDesign(id, want); err != nil {
		t.Fatal(err)
	}
	if got := ReadIconDesign(id); got == nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("design not restored: %#v", got)
	}
	if ReadIconDesign("../other") != nil {
		t.Fatal("invalid ID accepted")
	}
	for _, invalid := range []IconDesign{
		{Background: []string{"red"}, Ink: want.Ink, Letter: "Z"},
		{Background: want.Background, Ink: nil, Letter: "Z"},
		{Background: want.Background, Ink: want.Ink, Letter: "ABC"},
	} {
		if err := SaveIconDesign(id, invalid); err == nil {
			t.Fatalf("accepted invalid design: %#v", invalid)
		}
	}
}
