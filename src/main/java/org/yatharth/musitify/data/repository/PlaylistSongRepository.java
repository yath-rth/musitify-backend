package org.yatharth.musitify.data.repository;

import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.stereotype.Repository;
import org.yatharth.musitify.data.entity.Playlist_Song;

@Repository
public interface PlaylistSongRepository extends JpaRepository<Playlist_Song, Long> {

}
