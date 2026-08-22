package org.yatharth.musitify.model;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

@AllArgsConstructor
@NoArgsConstructor
@Data
@Builder
public class MPlaylist_Song {
    private String playlist_id;
    private String song_id;
    private int position;
    private long added_on;
}
