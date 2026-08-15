package org.yatharth.musitify.model;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

import java.util.List;

@AllArgsConstructor
@NoArgsConstructor
@Data
@Builder
public class SyncLibraryPayload {
    private String device_id;
    private String user_id;
    private List<MPlaylist> playlists;
    private List<MSong> songs;
    private List<MPlaylist_Song> playlist_songs;
    private List<MUser_Song> liked_songs;

    public String toString() {
        return "SyncLibraryPayload{" +
                "device_id='" + device_id + "'\n" +
                ", user_id='" + user_id + "'\n" +
                ", playlists=" + playlists + "\n" +
                ", songs=" + songs + "\n" +
                ", playlist_songs=" + playlist_songs + "\n" +
                ", liked_songs=" + liked_songs +
                '}';
    }
}
