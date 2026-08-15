package org.yatharth.musitify.data.entity;

import jakarta.persistence.*;
import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

@Entity
@Table(
        name = "Playlist_song",
        uniqueConstraints = {
                @UniqueConstraint(
                        name = "uq_playlist_song",
                        columnNames = {"playlist_id", "song_id"}
                )
        }
)
@Builder
@NoArgsConstructor
@AllArgsConstructor
@Data
public class Playlist_Song {
    @Id
    @GeneratedValue(strategy = jakarta.persistence.GenerationType.IDENTITY)
    private Long id;
    private String playlist_id;
    private String song_id;
    private long added_on;
}
