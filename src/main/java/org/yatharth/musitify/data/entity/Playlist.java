package org.yatharth.musitify.data.entity;

import jakarta.persistence.*;
import lombok.*;

@Entity
@Table(name = "Playlists")
@Builder
@NoArgsConstructor
@AllArgsConstructor
@Data
public class Playlist {
    @Id
    private String id;

    @Column(name = "user_id")
    private String userId;

    @Column(name = "playlist_name")
    private String playlistName;

    @Column(name = "created_on")
    private long createdOn;
}
