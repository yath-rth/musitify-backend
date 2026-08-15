package org.yatharth.musitify.model;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.yatharth.musitify.data.entity.Playlist;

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
}
