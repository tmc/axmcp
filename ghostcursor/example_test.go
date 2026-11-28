package ghostcursor_test

import (
	"fmt"

	"github.com/tmc/axmcp/ghostcursor"
)

func Example() {
	cursor := ghostcursor.New(ghostcursor.Config{Enabled: true})
	defer cursor.Close()
	fmt.Println(cursor.Enabled())
	// Output: true
}
