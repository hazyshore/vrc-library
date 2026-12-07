package productfolder

import "testing"

func TestMatch(t *testing.T) {
	for _, tc := range []struct {
		files []string
		want  bool
	}{
		{[]string{"Manuka_Fuwatoro_hair.zip", "Shinra_Fuwatoro_hair.zip", "Kumaly_Fuwatoro hair_V1.0.1.zip", "【先装这个】__Material_Fuwatoro_hair.zip", "__PSD_Fuwatoro_hair.zip"}, true},
		{[]string{"Manuka/Hair.zip", "Shinra/Hair.zip", "Materials.zip"}, true},
		{[]string{"Manuka.zip", "Shinra.zip", "Materials.zip"}, true},
		{[]string{"Manuka_Hair.zip", "Shinra_Hair.zip", "Other Outfit.zip"}, false},
		{[]string{"Manuka_Hair.zip", "Shinra_Dress.zip"}, false},
		{[]string{"model-project.7z", "world-project.7z"}, false},
	} {
		if got := Match(tc.files); got != tc.want {
			t.Errorf("Match(%v) = %v", tc.files, got)
		}
	}
}
