package org.yatharth.musitify.model;

import lombok.AllArgsConstructor;
import lombok.NoArgsConstructor;

@AllArgsConstructor
@NoArgsConstructor
public class MPlaylist_Song {
    private String playlist_id;
    private String song_id;
    private long added_on;
}
