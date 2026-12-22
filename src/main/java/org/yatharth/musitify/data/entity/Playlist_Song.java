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

    @Column(name = "playlist_id")
    private String playlistId;

    @Column(name = "song_id")
    private String songId;

    private int position;

    @Column(name = "added_on")
    private long addedOn;

    @Column(name = "last_modified")
    private long lastModified;

    private boolean deleted;
}
