package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestWatch(t *testing.T) {
	d := t.TempDir()
	s, e := openStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	s.db.Exec("CREATE TABLE observations (host TEXT,path TEXT,value TEXT, PRIMARY KEY(host,path))")
	p := filepath.Join(d, "test.yaml")
	for _, v := range []string{"a", "b", "b"} {
		if e = os.WriteFile(p, []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
		scanWatched(context.Background(), s, "test", d)
	}
	var n int
	if e = s.db.QueryRow("select count(*) from changes where category='config'").Scan(&n); e != nil || n != 1 {
		t.Fatal(n, e)
	}
}
