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
    private String user_id;
    private String playlist_name;
    private long created_on;
}
