package org.yatharth.musitify.util;

import java.text.Normalizer;
import java.util.List;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

public class SongNormalizer {

    private static final List<Pattern> COSMETIC_NOISE = List.of(
            Pattern.compile("\\(official.*?\\)|\\[official.*?\\]", Pattern.CASE_INSENSITIVE),
            Pattern.compile("\\(lyric.*?\\)|\\[lyric.*?\\]", Pattern.CASE_INSENSITIVE),
            Pattern.compile("\\(audio\\)|\\[audio\\]", Pattern.CASE_INSENSITIVE),
            Pattern.compile("\\(hd\\)|\\[hd\\]|\\(hq\\)|\\[hq\\]", Pattern.CASE_INSENSITIVE),
            Pattern.compile("\\(explicit\\)|\\[explicit\\]", Pattern.CASE_INSENSITIVE) // explicit tag ≠ different song
    );

    private static final Pattern VERSION_MARKER = Pattern.compile(
            "\\((remaster(ed)?( \\d{4})?|live|acoustic|deluxe|radio edit|extended|instrumental|clean|demo)\\)",
            Pattern.CASE_INSENSITIVE
    );

    public static class NormalizedSong {
        public final String normalizedTitle;   // core title, version-agnostic
        public final String versionTag;        // "", "live", "remastered", "acoustic", etc.

        public NormalizedSong(String normalizedTitle, String versionTag) {
            this.normalizedTitle = normalizedTitle;
            this.versionTag = versionTag;
        }
    }

    public static NormalizedSong normalize(String rawTitle) {
        String s = Normalizer.normalize(rawTitle, Normalizer.Form.NFKD)
                .replaceAll("\\p{M}", "")
                .toLowerCase();

        // pull out feat./ft. into nothing (doesn't define a "version")
        s = s.replaceAll("\\(feat\\..*?\\)|\\[feat\\..*?\\]|\\(ft\\..*?\\)", "");

        // extract version tag BEFORE stripping it
        String versionTag = "";
        Matcher vm = VERSION_MARKER.matcher(s);
        if (vm.find()) {
            versionTag = vm.group(1).replaceAll("\\s+\\d{4}", "").trim(); // "remastered 2009" -> "remastered"
        }
        s = VERSION_MARKER.matcher(s).replaceAll("");

        // strip true cosmetic noise
        for (Pattern p : COSMETIC_NOISE) s = p.matcher(s).replaceAll("");

        s = s.replaceAll("[^a-z0-9\\s]", "").replaceAll("\\s+", " ").trim();

        return new NormalizedSong(s, versionTag);
    }

}
