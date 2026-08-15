package org.yatharth.musitify.data.entity;

import jakarta.persistence.Entity;
import jakarta.persistence.GeneratedValue;
import jakarta.persistence.Id;
import jakarta.persistence.Table;
import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;

@Entity
@Table(name = "Playlist_song")
@NoArgsConstructor
@AllArgsConstructor
@Data
public class Playlist_Song {
    @Id
    @GeneratedValue( strategy = jakarta.persistence.GenerationType.IDENTITY)
    private Long id;
    private String playlist_id;
    private String song_id;
    private long added_on;
}
