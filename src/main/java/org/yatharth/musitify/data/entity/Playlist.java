package org.yatharth.musitify.data.entity;

import jakarta.persistence.*;
import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.Generated;
import lombok.NoArgsConstructor;

@Entity
@Table(name = "Playlists")
@NoArgsConstructor
@AllArgsConstructor
@Data
public class Playlist {
    @Id
    private String id;
    private String user_id;
    private String playlistName;
    private long created_on;
}
