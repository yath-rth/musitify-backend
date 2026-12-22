package org.yatharth.musitify.data.entity;

import jakarta.persistence.*;
import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

@Entity
@Table(name = "Playlists", uniqueConstraints = {
        @UniqueConstraint(name = "uq_user_playlist", columnNames = {"user_id", "playlist_name"})
})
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

    @Column(name = "last_modified")
    private long lastModified;

    private boolean deleted;
}
