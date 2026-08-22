package org.yatharth.musitify.model.payload;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.yatharth.musitify.model.MPlaylist;
import org.yatharth.musitify.model.MPlaylist_Song;
import org.yatharth.musitify.model.MSong;

import java.util.List;

@AllArgsConstructor
@NoArgsConstructor
@Data
@Builder
public class SyncLibraryPayload {
    private String device_id;
    private List<MPlaylist> playlists;
    private List<MSong> songs;
    private List<MPlaylist_Song> playlist_songs;

    public String toString() {
        return "SyncLibraryPayload{" +
                "device_id='" + device_id + "'\n" +
                ", playlists=" + playlists + "\n" +
                ", songs=" + songs + "\n" +
                ", playlist_songs=" + playlist_songs + "\n" +
                '}';
    }
}
