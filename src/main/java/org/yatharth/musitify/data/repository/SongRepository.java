package org.yatharth.musitify.data.repository;

import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.data.jpa.repository.Query;
import org.springframework.stereotype.Repository;
import org.yatharth.musitify.data.entity.Song;
import org.yatharth.musitify.model.MSong;

import java.util.List;

@Repository
public interface SongRepository extends JpaRepository<Song, Long> {

}
