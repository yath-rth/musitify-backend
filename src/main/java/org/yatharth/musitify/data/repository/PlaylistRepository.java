package org.yatharth.musitify.data.repository;

import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.stereotype.Repository;
import org.yatharth.musitify.data.entity.Playlist;

import java.util.List;

@Repository
public interface PlaylistRepository extends JpaRepository<Playlist, Long> {

    List<Playlist> getPlaylistsByUserId(String user_id);
    
    Playlist findPlaylistByPlaylistNameAndUserId(String playlistName, String userId);

    Playlist findPlaylistByIdAndUserId(String playlistUuid, String userId);
}
