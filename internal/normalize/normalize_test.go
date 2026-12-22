package normalize

import "testing"

func TestNormalize(t *testing.T) {
	tests := []struct {
		name, in string
		want     Result
	}{
		{"plain", "Yesterday", Result{"yesterday", ""}},
		{"accents", "Café Del Mar", Result{"cafe del mar", ""}},
		{"diacritics", "Señorita Über", Result{"senorita uber", ""}},
		{"feat", "Song (feat. Someone)", Result{"song", ""}},
		{"feat brackets", "Song [feat. A & B]", Result{"song", ""}},
		{"ft", "Song (ft. X)", Result{"song", ""}},
		{"official video", "Hello (Official Music Video)", Result{"hello", ""}},
		{"official brackets", "Hello [Official Audio]", Result{"hello", ""}},
		{"lyrics", "Hello (Lyrics)", Result{"hello", ""}},
		{"lyric video", "Hello [Lyric Video]", Result{"hello", ""}},
		{"audio hd explicit", "Hello (Audio) [HD] (Explicit)", Result{"hello", ""}},
		{"live", "Hello (Live)", Result{"hello", "live"}},
		{"remastered year", "Here Comes the Sun (Remastered 2009)", Result{"here comes the sun", "remastered"}},
		{"remaster year", "Song (Remaster 2011)", Result{"song", "remaster"}},
		{"acoustic + feat", "Song (feat. X) (Acoustic)", Result{"song", "acoustic"}},
		{"radio edit", "Song (Radio Edit)", Result{"song", "radio edit"}},
		{"punctuation", "Don't Stop Me Now!", Result{"dont stop me now", ""}},
		{"dash", "AC/DC - Thunderstruck", Result{"acdc thunderstruck", ""}},
		{"whitespace", "  Hello \t  World\n ", Result{"hello world", ""}},
		{"fullwidth", "ＡＢＣ", Result{"abc", ""}},
		{"empty", "", Result{"", ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Normalize(tt.in); got != tt.want {
				t.Errorf("Normalize(%q) = %+v, want %+v", tt.in, got, tt.want)
			}
		})
	}
}
