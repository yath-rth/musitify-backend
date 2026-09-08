package org.yatharth.musitify.data.repository;

import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.stereotype.Repository;
import org.yatharth.musitify.data.entity.Playlist_Song;

import java.util.List;

@Repository
public interface PlaylistSongRepository extends JpaRepository<Playlist_Song, Long> {

    List<Playlist_Song> getPlaylistSongsByPlaylistIdIsIn(List<String> playlistIds);

    Playlist_Song getPlaylist_SongBySongIdAndPlaylistId(String songId, String playlistId);
}
