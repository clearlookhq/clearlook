package main

import (
	"database/sql"
	"fmt"
	"os"
	"strings"

	_ "github.com/duckdb/duckdb-go/v2"
)

func main() {
	db, err := sql.Open("duckdb", os.Args[1]+"?access_mode=read_only")
	if err != nil { panic(err) }
	rows, err := db.Query(os.Args[2])
	if err != nil { panic(err) }
	cols, _ := rows.Columns()
	fmt.Println(strings.Join(cols, "\t"))
	for rows.Next() {
		v := make([]any, len(cols)); p := make([]any, len(cols))
		for i := range v { p[i] = &v[i] }
		rows.Scan(p...)
		s := []string{}
		for _, x := range v { s = append(s, fmt.Sprint(x)) }
		fmt.Println(strings.Join(s, "\t"))
	}
}
