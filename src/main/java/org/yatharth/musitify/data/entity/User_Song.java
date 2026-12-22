package org.yatharth.musitify.data.entity;

import jakarta.persistence.*;
import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

@Entity
@Table(
        name = "user_song",
        uniqueConstraints = {
                @UniqueConstraint(
                        name = "uq_user_song",
                        columnNames = {"user_id", "song_id"}
                )
        })
@Builder
@NoArgsConstructor
@AllArgsConstructor
@Data
public class User_Song {
    @Id
    @GeneratedValue(strategy = GenerationType.IDENTITY)
    private int id;
    @Column(name = "song_id")
    private String songId;

    @Column(name = "user_id")
    private String userId;

    @Column(name = "added_on")
    private long addedOn;

    @Column(name = "last_modified")
    private long lastModified;

    private boolean deleted;
}
