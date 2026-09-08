package org.yatharth.musitify.data.repository;

import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.stereotype.Repository;
import org.yatharth.musitify.data.entity.User_Song;

import java.util.List;

@Repository
public interface UserSongRepository extends JpaRepository<User_Song, Long> {

    List<User_Song> findAllByUserId(String userId);

    User_Song findUser_SongByUserIdAndSongId(String userId, String songId);
}
