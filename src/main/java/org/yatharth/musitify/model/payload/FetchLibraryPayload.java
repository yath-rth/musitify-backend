package org.yatharth.musitify.model.payload;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.yatharth.musitify.model.MPlaylist;
import org.yatharth.musitify.model.MPlaylist_Song;
import org.yatharth.musitify.model.MSong;

import java.util.List;

@Data
@AllArgsConstructor
@NoArgsConstructor
@Builder
public class FetchLibraryPayload {
    private List<MSong> likedSongs;
    private List<MPlaylist> playlists;
    private List<MPlaylist_Song> playlist_songs;
}
