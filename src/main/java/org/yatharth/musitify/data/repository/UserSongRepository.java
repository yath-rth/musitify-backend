package org.yatharth.musitify.data.repository;

import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.stereotype.Repository;
import org.yatharth.musitify.data.entity.User_Song;

@Repository
public interface UserSongRepository extends JpaRepository<User_Song, Long> {

}
