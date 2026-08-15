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
    private String song_id;
    private String user_id;
    private long added_on;
}
