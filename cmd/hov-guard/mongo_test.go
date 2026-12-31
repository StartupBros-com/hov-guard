package main

import (
	"testing"

	"github.com/StartupBros-com/hov-guard/internal/host/os"
)

func TestDecideMongoScriptFiles(t *testing.T) {
	l := newLab(t)
	for name, text := range map[string]string{
		"reset.js": "db.getSiblingDB('shop').dropDatabase();\n",
		"empty.js": "// wipes what is there\ndb.orders.deleteMany({});\n",
		"read.js":  "// never db.dropDatabase() here\nprintjson(db.orders.find().limit(3));\n",
	} {
		if err := os.WriteFile(l.repo+"/"+name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const hosted = `"mongodb+srv://db.example.net/shop"`
	l.check(t, []decideCase{
		{"--file", "{repo}", `mongosh ` + hosted + ` --file reset.js`, ruleDatabase, "", "override"},
		{"-f", "{repo}", `mongosh ` + hosted + ` -f empty.js`, ruleDatabase, "", "override"},
		{"as an argument", "{repo}", `mongosh ` + hosted + ` reset.js`, ruleDatabase, "", "override"},
		{"with no address", "{repo}", `mongosh reset.js`, ruleDatabase, "", "override"},
		{"on standard input", "{repo}", `mongosh ` + hosted + ` < reset.js`, ruleDatabase, "", "override"},
		{"from cat", "{repo}", `cat empty.js | mongosh ` + hosted, ruleDatabase, "", "override"},
		{"written by this command", "{repo}", "printf 'db.dropDatabase()' > w.js && mongosh " + hosted + " w.js", ruleDatabase, "", "override"},
		{"named a second time", "{repo}", `HOV_GUARD_REMOVE=shop mongosh ` + hosted + ` --file reset.js`, "", "", ""},
		{"a database for tests here", "{repo}", `mongosh mongodb://localhost/app_test empty.js`, "", "", ""},
		{"a script that only reads", "{repo}", `mongosh ` + hosted + ` --file read.js`, "", "", ""},
		{"a script that is not there", "{repo}", `mongosh ` + hosted + ` --file gone.js`, "", "", ""},
		{"on another machine", "{repo}", `ssh box "mongosh --file reset.js"`, "", "", ""},
	})
}
