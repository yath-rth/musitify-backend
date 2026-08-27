package org.yatharth.musitify.data.repository;

import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.data.jpa.repository.Query;
import org.springframework.stereotype.Repository;
import org.yatharth.musitify.data.entity.UserActions;

import java.util.List;

@Repository
public interface UserActionsRepository extends JpaRepository<UserActions, Long> {

    @Query("SELECT u FROM UserActions u WHERE u.userId = :userId AND u.id > :idAfter ORDER BY u.createdAt")
    List<UserActions> getUserActionsByIdAfter(int idAfter, String userId);

}
