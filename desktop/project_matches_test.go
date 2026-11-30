package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestFilterProjectMatches(t *testing.T) {
	var out map[string]any
	err := json.Unmarshal([]byte(`{
 "items":[
 {"id":"pose","booth":"10","title":"AvaPo!"},
 {"id":"copy","booth":"10","title":"AvaPo! version 2"},
 {"id":"other","booth":"20","title":"AvaPo! add-on"},
 {"id":"bundle","title":"Unrelated model","hits":35},
 {"id":"single","title":"HairClip"},
 {"id":"world","title":"AvaPo!","files":[{"n":"world.VRCW"}],"imported":true},
 {"id":"compiled","title":"AvaPo!","dir":"Models/VRCA/Misc","imported":true},
 {"id":"history","title":"Previously imported","imported":true}],
 "links":{"pose":["g1","g2","shared"],"copy":["g2","g3"],"other":["shared"],"bundle":["dep1","dep2"],"single":["s"],"compiled":["g1","g2"]}
 }`), &out)
	if err != nil {
		t.Fatal(err)
	}
	project := projectAssets{paths: map[string]string{
		"g1": "Assets/AvaPo/a.cs", "g2": "Assets/AvaPo/b.cs", "g3": "Assets/AvaPo/c.cs", "shared": "Assets/AvaPo/editor.cs",
		"dep1": "Assets/GoGoLoco/a.anim", "dep2": "Packages/com.poiyomi.toon/b.shader", "s": "Assets/HairClip/clip.fbx",
	}}
	imports := []importRecord{{Item: "copy", Time: 2}}
	filterProjectMatches(out, project, imports)
	rows := out["items"].([]any)
	if len(rows) != 2 {
		t.Fatalf("unexpected products: %v", rows)
	}
	pose := rows[0].(map[string]any)
	if pose["id"] != "pose" || pose["hits"] != 3 || pose["imported"] != true || imports[0].Item != "pose" || rows[1].(map[string]any)["id"] != "history" {
		t.Fatal(rows, imports)
	}
	if !reflect.DeepEqual(out["links"], map[string]any{"pose": []any{"g1", "g2", "g3"}}) {
		t.Fatal(out["links"])
	}
}
